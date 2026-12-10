package modifier

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// numKind is which of the JVM's number types a value is. The distinction is not
// pedantry: several functions branch on it, and a value written back into the
// document has to look the way the reference implementation would print it.
type numKind int

const (
	numInt     numKind = iota // Integer
	numLong                   // Long
	numBigInt                 // BigInteger
	numDouble                 // Double
	numDecimal                // BigDecimal
)

// number is one number, tagged with the type the reference implementation holds
// it in.
type number struct {
	kind numKind
	i    int64
	big  *big.Int
	dec  *decimal
	f    float64
}

func intNumber(value int32) number  { return number{kind: numInt, i: int64(value)} }
func longNumber(value int64) number { return number{kind: numLong, i: value} }
func doubleNumber(value float64) number {
	return number{kind: numDouble, f: value}
}
func bigIntNumber(value *big.Int) number { return number{kind: numBigInt, big: value} }
func decimalNumber(value *decimal) number {
	return number{kind: numDecimal, dec: value}
}

// literal renders the number as the text to store in the document.
func (n number) literal() json.Number { return json.Number(n.text()) }

func (n number) text() string {
	switch n.kind {
	case numInt, numLong:
		return strconv.FormatInt(n.i, 10)
	case numBigInt:
		return n.big.String()
	case numDecimal:
		return n.dec.String()
	}
	return javaDoubleText(n.f)
}

// numberOfLiteral reads a JSON number the way the reference implementation's
// parser does: an integer that fits an int, then a long, then a BigInteger, and
// anything with a fraction or an exponent is a double.
func numberOfLiteral(text string) (number, bool) {
	if !strings.ContainsAny(text, ".eE") {
		if value, err := strconv.ParseInt(text, 10, 32); err == nil {
			return intNumber(int32(value)), true
		}
		if value, err := strconv.ParseInt(text, 10, 64); err == nil {
			return longNumber(value), true
		}
		if value, ok := new(big.Int).SetString(text, 10); ok {
			return bigIntNumber(value), true
		}
		return number{}, false
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return number{}, false
	}
	return doubleNumber(value), true
}

// toNumber is Objects.toNumber: a number as it stands, a string parsed as an
// int, then a long, then a double, and anything else nothing.
func toNumber(value any) (number, bool) {
	switch typed := value.(type) {
	case json.Number:
		return numberOfLiteral(string(typed))
	case string:
		if parsed, err := strconv.ParseInt(typed, 10, 32); err == nil {
			return intNumber(int32(parsed)), true
		}
		if parsed, err := strconv.ParseInt(typed, 10, 64); err == nil {
			return longNumber(parsed), true
		}
		if parsed, err := strconv.ParseFloat(typed, 64); err == nil {
			return doubleNumber(parsed), true
		}
	}
	return number{}, false
}

// doubleValue is Number.doubleValue.
func (n number) doubleValue() float64 {
	switch n.kind {
	case numInt, numLong:
		return float64(n.i)
	case numBigInt:
		value, _ := new(big.Float).SetInt(n.big).Float64()
		return value
	case numDecimal:
		return n.dec.doubleValue()
	}
	return n.f
}

// longValue is Number.longValue: truncation towards zero for a floating point
// value, and the low order bits for an integer too large to fit.
func (n number) longValue() int64 {
	switch n.kind {
	case numInt, numLong:
		return n.i
	case numBigInt:
		return n.big.Int64()
	case numDecimal:
		return n.dec.integerValue().Int64()
	}
	return doubleToLong(n.f)
}

// intValue is Number.intValue, which is longValue narrowed to 32 bits.
func (n number) intValue() int32 {
	switch n.kind {
	case numInt:
		return int32(n.i)
	case numDouble:
		return doubleToInt(n.f)
	}
	return int32(n.longValue())
}

// toDecimal is BigDecimal.valueOf for every kind: the reference implementation
// converts a Double through its shortest text, so that is what is done here.
func (n number) toDecimal() *decimal {
	switch n.kind {
	case numInt, numLong:
		return &decimal{unscaled: big.NewInt(n.i)}
	case numBigInt:
		return &decimal{unscaled: new(big.Int).Set(n.big)}
	case numDecimal:
		return n.dec
	}
	value, _ := decimalValueOf(n.f)
	return value
}

// decimal is a BigDecimal: an unscaled integer and a scale.
type decimal struct {
	unscaled *big.Int
	scale    int
}

// String is BigDecimal.toString: plain when the scale is positive and the
// adjusted exponent is at least -6, scientific outside that, with a "+" on a
// positive exponent.
func (d *decimal) String() string {
	sign := ""
	magnitude := d.unscaled
	if magnitude.Sign() < 0 {
		sign = "-"
		magnitude = new(big.Int).Neg(magnitude)
	}
	digits := magnitude.String()
	if d.scale == 0 {
		return sign + digits
	}
	adjusted := len(digits) - 1 - d.scale
	if d.scale > 0 && adjusted >= -6 {
		padding := d.scale - len(digits)
		if padding >= 0 {
			return sign + "0." + strings.Repeat("0", padding) + digits
		}
		split := len(digits) - d.scale
		return sign + digits[:split] + "." + digits[split:]
	}
	exponent := strconv.Itoa(adjusted)
	if adjusted >= 0 {
		exponent = "+" + exponent
	}
	if len(digits) == 1 {
		return sign + digits + "E" + exponent
	}
	return sign + digits[:1] + "." + digits[1:] + "E" + exponent
}

// doubleValue is BigDecimal.doubleValue, correctly rounded.
func (d *decimal) doubleValue() float64 {
	ratio := new(big.Rat).SetInt(d.unscaled)
	switch {
	case d.scale > 0:
		ratio.Quo(ratio, new(big.Rat).SetInt(pow10(d.scale)))
	case d.scale < 0:
		ratio.Mul(ratio, new(big.Rat).SetInt(pow10(-d.scale)))
	}
	value, _ := ratio.Float64()
	return value
}

// integerValue truncates towards zero, which is what intValue and longValue
// start from.
func (d *decimal) integerValue() *big.Int {
	if d.scale <= 0 {
		return new(big.Int).Mul(d.unscaled, pow10(-d.scale))
	}
	quotient, _ := new(big.Int).QuoRem(d.unscaled, pow10(d.scale), new(big.Int))
	return quotient
}

func (d *decimal) multiply(other *decimal) *decimal {
	return &decimal{
		unscaled: new(big.Int).Mul(d.unscaled, other.unscaled),
		scale:    d.scale + other.scale,
	}
}

// roundingMode is java.math.RoundingMode, at least the part of it a function
// argument can name.
type roundingMode int

const (
	roundUp roundingMode = iota
	roundDown
	roundCeiling
	roundFloor
	roundHalfUp
	roundHalfDown
	roundHalfEven
	roundUnnecessary
)

func parseRoundingMode(name string) (roundingMode, bool) {
	switch strings.ToUpper(name) {
	case "UP":
		return roundUp, true
	case "DOWN":
		return roundDown, true
	case "CEILING":
		return roundCeiling, true
	case "FLOOR":
		return roundFloor, true
	case "HALF_UP":
		return roundHalfUp, true
	case "HALF_DOWN":
		return roundHalfDown, true
	case "HALF_EVEN":
		return roundHalfEven, true
	case "UNNECESSARY":
		return roundUnnecessary, true
	}
	return 0, false
}

// setScale returns the value rounded to scale decimal places. A false ok is the
// ArithmeticException an inexact UNNECESSARY rounding raises.
func (d *decimal) setScale(scale int, mode roundingMode) (*decimal, bool) {
	if d.scale == scale {
		return d, true
	}
	if d.scale < scale {
		return &decimal{
			unscaled: new(big.Int).Mul(d.unscaled, pow10(scale-d.scale)),
			scale:    scale,
		}, true
	}
	divisor := pow10(d.scale - scale)
	quotient, remainder := new(big.Int).QuoRem(d.unscaled, divisor, new(big.Int))
	negative := d.unscaled.Sign() < 0
	if remainder.Sign() != 0 {
		twice := new(big.Int).Abs(remainder)
		twice.Lsh(twice, 1)
		increment := false
		switch mode {
		case roundUp:
			increment = true
		case roundDown:
		case roundCeiling:
			increment = !negative
		case roundFloor:
			increment = negative
		case roundHalfUp:
			increment = twice.Cmp(divisor) >= 0
		case roundHalfDown:
			increment = twice.Cmp(divisor) > 0
		case roundHalfEven:
			comparison := twice.Cmp(divisor)
			increment = comparison > 0 || (comparison == 0 && quotient.Bit(0) == 1)
		case roundUnnecessary:
			return nil, false
		}
		if increment {
			if negative {
				quotient.Sub(quotient, big.NewInt(1))
			} else {
				quotient.Add(quotient, big.NewInt(1))
			}
		}
	}
	return &decimal{unscaled: quotient, scale: scale}, true
}

// decimalFromText parses the text of a JSON number or of a Java double, which is
// what BigDecimal(String) accepts.
func decimalFromText(text string) (*decimal, bool) {
	text = strings.TrimSpace(text)
	negative := false
	if text != "" {
		switch text[0] {
		case '-':
			negative = true
			text = text[1:]
		case '+':
			text = text[1:]
		}
	}
	exponent := 0
	if index := strings.IndexAny(text, "eE"); index >= 0 {
		parsed, err := strconv.Atoi(text[index+1:])
		if err != nil {
			return nil, false
		}
		exponent = parsed
		text = text[:index]
	}
	fraction := 0
	if index := strings.IndexByte(text, '.'); index >= 0 {
		fraction = len(text) - index - 1
		text = text[:index] + text[index+1:]
	}
	if text == "" {
		return nil, false
	}
	unscaled, ok := new(big.Int).SetString(text, 10)
	if !ok {
		return nil, false
	}
	if negative {
		unscaled.Neg(unscaled)
	}
	return &decimal{unscaled: unscaled, scale: fraction - exponent}, true
}

// decimalFromDouble is new BigDecimal(double): the exact binary value, which is
// what divideAndRound rounds.
func decimalFromDouble(value float64) (*decimal, bool) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, false
	}
	ratio := new(big.Rat).SetFloat64(value)
	if ratio == nil {
		return nil, false
	}
	denominator := new(big.Int).Set(ratio.Denom())
	scale := 0
	for denominator.Bit(0) == 0 {
		denominator.Rsh(denominator, 1)
		scale++
	}
	if denominator.Cmp(big.NewInt(1)) != 0 {
		return nil, false
	}
	five := new(big.Int).Exp(big.NewInt(5), big.NewInt(int64(scale)), nil)
	return &decimal{unscaled: new(big.Int).Mul(ratio.Num(), five), scale: scale}, true
}

// decimalValueOf is BigDecimal.valueOf(double): the shortest decimal that reads
// back as the same double, which is what multiplyAndRound rounds.
func decimalValueOf(value float64) (*decimal, bool) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, false
	}
	return decimalFromText(javaDoubleText(value))
}

func pow10(exponent int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil)
}

// doubleToLong is the narrowing conversion Java performs for a double: truncate
// towards zero, saturate at the ends of the range, and map NaN to zero.
func doubleToLong(value float64) int64 {
	switch {
	case math.IsNaN(value):
		return 0
	case value >= math.MaxInt64:
		return math.MaxInt64
	case value <= math.MinInt64:
		return math.MinInt64
	}
	return int64(value)
}

// doubleToInt is doubleToLong narrowed to 32 bits, again saturating.
func doubleToInt(value float64) int32 {
	switch {
	case math.IsNaN(value):
		return 0
	case value >= math.MaxInt32:
		return math.MaxInt32
	case value <= math.MinInt32:
		return math.MinInt32
	}
	return int32(value)
}

// javaDoubleText is Double.toString: the shortest decimal that reads back as the
// same double, laid out the way Java lays it out. That is plain notation between
// 1e-3 and 1e7, computerized scientific notation outside that, always at least
// one digit after the point, and never a "+" in the exponent.
func javaDoubleText(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "Infinity"
	case math.IsInf(value, -1):
		return "-Infinity"
	case value == 0:
		if math.Signbit(value) {
			return "-0.0"
		}
		return "0.0"
	}
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	// "1.234e+05" gives the shortest digits and the exponent of the first one.
	scientific := strconv.FormatFloat(value, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(scientific, "e")
	exponent, _ := strconv.Atoi(exponentText)
	digits := strings.Replace(mantissa, ".", "", 1)
	if exponent >= -3 && exponent <= 6 {
		if exponent >= 0 {
			integer, fraction := digits, "0"
			if len(digits) > exponent+1 {
				integer, fraction = digits[:exponent+1], digits[exponent+1:]
			} else {
				integer += strings.Repeat("0", exponent+1-len(digits))
			}
			return sign + integer + "." + fraction
		}
		return sign + "0." + strings.Repeat("0", -exponent-1) + digits
	}
	fraction := "0"
	if len(digits) > 1 {
		fraction = digits[1:]
	}
	return sign + digits[:1] + "." + fraction + "E" + strconv.Itoa(exponent)
}

// javaString is java.util.Objects.toString: what concat, join and toString write
// for a value that is not a String.
func javaString(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case json.Number:
		if parsed, ok := numberOfLiteral(string(typed)); ok {
			return parsed.text()
		}
		return string(typed)
	case *doc.Object:
		var builder strings.Builder
		builder.WriteByte('{')
		for index, key := range typed.Keys() {
			if index > 0 {
				builder.WriteString(", ")
			}
			member, _ := typed.Get(key)
			builder.WriteString(key)
			builder.WriteByte('=')
			builder.WriteString(javaString(member))
		}
		builder.WriteByte('}')
		return builder.String()
	case *doc.Array:
		var builder strings.Builder
		builder.WriteByte('[')
		for index, item := range typed.Items() {
			if index > 0 {
				builder.WriteString(", ")
			}
			builder.WriteString(javaString(item))
		}
		builder.WriteByte(']')
		return builder.String()
	}
	return fmt.Sprint(value)
}

// arrayOf collects values into a document array, which is what a function that
// returns a List has to return.
func arrayOf(items []any) *doc.Array {
	array := doc.NewArray()
	for _, item := range items {
		array.Append(item)
	}
	return array
}

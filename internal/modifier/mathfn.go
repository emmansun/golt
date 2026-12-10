package modifier

import (
	"encoding/json"
	"math"
	"math/big"
)

// The arithmetic functions. The reference implementation works in the JVM's
// number types, and so does this: which type a result has is part of the answer,
// because 3 and 3.0 are different documents.

// comparableNumber is a number a max or min can use: an Integer, a Long or a
// Double, or a string that parses as one. A BigInteger or a BigDecimal is
// skipped, which is what the reference implementation does by omission.
func comparableNumber(value any) (number, bool) {
	parsed, ok := toNumber(value)
	if !ok {
		return number{}, false
	}
	switch parsed.kind {
	case numInt, numLong, numDouble:
		return parsed, true
	}
	return number{}, false
}

// toInteger is Objects.toInteger.
func toInteger(value any) (int32, bool) {
	switch value.(type) {
	case json.Number, string:
	default:
		return 0, false
	}
	parsed, ok := toNumber(value)
	if !ok {
		return 0, false
	}
	return parsed.intValue(), true
}

// toLong is Objects.toLong.
func toLong(value any) (int64, bool) {
	switch value.(type) {
	case json.Number, string:
	default:
		return 0, false
	}
	parsed, ok := toNumber(value)
	if !ok {
		return 0, false
	}
	return parsed.longValue(), true
}

// toDouble is Objects.toDouble.
func toDouble(value any) (float64, bool) {
	switch value.(type) {
	case json.Number, string:
	default:
		return 0, false
	}
	parsed, ok := toNumber(value)
	if !ok {
		return 0, false
	}
	return parsed.doubleValue(), true
}

// newMax and newMin pick the largest and the smallest of their arguments, in the
// type the winner came from.
func newMax() function { return extremeFunction(true) }
func newMin() function { return extremeFunction(false) }

func extremeFunction(wantMax bool) function {
	return baseFunction(
		func(args []any) optional { return extreme(args, wantMax) },
		func(arg any) optional {
			// A single number is already the answer; a single value of any
			// other type is not a number at all.
			if _, isNumber := arg.(json.Number); isNumber {
				return present(arg)
			}
			return absent()
		},
	)
}

func extreme(args []any, wantMax bool) optional {
	intPart := int32(math.MaxInt32)
	longPart := int64(math.MaxInt64)
	doublePart := math.MaxFloat64
	if wantMax {
		intPart = math.MinInt32
		longPart = math.MinInt64
		doublePart = -math.MaxFloat64
	}

	found := false
	for _, arg := range args {
		parsed, ok := comparableNumber(arg)
		if !ok {
			continue
		}
		found = true
		switch parsed.kind {
		case numInt:
			intPart = pickInt(intPart, int32(parsed.i), wantMax)
		case numLong:
			longPart = pickLong(longPart, parsed.i, wantMax)
		default:
			doublePart = pickDouble(doublePart, parsed.f, wantMax)
		}
	}
	if !found {
		return absent()
	}

	// The winner is decided on long values, so a Double that ties with an
	// Integer loses to it, and the type that is returned follows from that.
	intValue := int64(intPart)
	doubleValue := doubleToLong(doublePart)
	if wantMax {
		switch {
		case intValue >= doubleValue && intValue >= longPart:
			return present(intNumber(intPart).literal())
		case longPart >= doubleValue:
			return present(longNumber(longPart).literal())
		}
		return present(doubleNumber(doublePart).literal())
	}
	switch {
	case intValue <= doubleValue && intValue <= longPart:
		return present(intNumber(intPart).literal())
	case longPart <= doubleValue:
		return present(longNumber(longPart).literal())
	}
	return present(doubleNumber(doublePart).literal())
}

func pickInt(current, candidate int32, wantMax bool) int32 {
	if (wantMax && candidate > current) || (!wantMax && candidate < current) {
		return candidate
	}
	return current
}

func pickLong(current, candidate int64, wantMax bool) int64 {
	if (wantMax && candidate > current) || (!wantMax && candidate < current) {
		return candidate
	}
	return current
}

func pickDouble(current, candidate float64, wantMax bool) float64 {
	if (wantMax && candidate > current) || (!wantMax && candidate < current) {
		return candidate
	}
	return current
}

// newAbs returns the absolute value of a number, keeping its type.
func newAbs() function {
	return singleFunction(func(arg any) optional {
		switch arg.(type) {
		case json.Number, string:
		default:
			return absent()
		}
		parsed, ok := toNumber(arg)
		if !ok {
			return absent()
		}
		switch parsed.kind {
		case numInt:
			value := int32(parsed.i)
			if value < 0 {
				value = -value
			}
			return present(intNumber(value).literal())
		case numLong:
			value := parsed.i
			if value < 0 {
				value = -value
			}
			return present(longNumber(value).literal())
		case numDouble:
			return present(doubleNumber(math.Abs(parsed.f)).literal())
		}
		return absent()
	})
}

// newAvg is the mean of the numbers, always a Double. Anything that is not a
// number is left out of both the sum and the count.
func newAvg() function {
	return listFunction(func(args []any) optional {
		sum := 0.0
		count := 0
		for _, arg := range args {
			parsed, ok := toNumber(arg)
			if !ok {
				continue
			}
			sum += parsed.doubleValue()
			count++
		}
		if count == 0 {
			return absent()
		}
		return present(doubleNumber(sum / float64(count)).literal())
	})
}

// newIntSum, newLongSum and newDoubleSum add up what can be read as their type.
// A value that cannot is skipped rather than failing the whole sum.
func newIntSum() function {
	return listFunction(func(args []any) optional {
		var sum int32
		for _, arg := range args {
			if value, ok := toInteger(arg); ok {
				sum += value
			}
		}
		return present(intNumber(sum).literal())
	})
}

func newLongSum() function {
	return listFunction(func(args []any) optional {
		var sum int64
		for _, arg := range args {
			if value, ok := toLong(arg); ok {
				sum += value
			}
		}
		return present(longNumber(sum).literal())
	})
}

func newDoubleSum() function {
	return listFunction(func(args []any) optional {
		sum := 0.0
		for _, arg := range args {
			if value, ok := toDouble(arg); ok {
				sum += value
			}
		}
		return present(doubleNumber(sum).literal())
	})
}

// The subtract functions only take two arguments of their own type: a sum of
// mixed types would have to pick a type, and the reference implementation
// declines to.
func newIntSubtract() function {
	return listFunction(func(args []any) optional {
		if len(args) != 2 {
			return absent()
		}
		left, ok := integerArgument(args[0])
		if !ok {
			return absent()
		}
		right, ok := integerArgument(args[1])
		if !ok {
			return absent()
		}
		return present(intNumber(int32(left - right)).literal())
	})
}

func newLongSubtract() function {
	return listFunction(func(args []any) optional {
		if len(args) != 2 {
			return absent()
		}
		left, ok := longArgument(args[0])
		if !ok {
			return absent()
		}
		right, ok := longArgument(args[1])
		if !ok {
			return absent()
		}
		return present(longNumber(left - right).literal())
	})
}

func newDoubleSubtract() function {
	return listFunction(func(args []any) optional {
		if len(args) != 2 {
			return absent()
		}
		left, ok := doubleArgument(args[0])
		if !ok {
			return absent()
		}
		right, ok := doubleArgument(args[1])
		if !ok {
			return absent()
		}
		return present(doubleNumber(left - right).literal())
	})
}

// newMultiply multiplies two numbers, in the widest type either of them needs.
func newMultiply() function {
	return listFunction(func(args []any) optional {
		if len(args) != 2 {
			return absent()
		}
		return multiplyNumbers(args[0], args[1])
	})
}

func multiplyNumbers(leftValue, rightValue any) optional {
	left, ok := toNumber(leftValue)
	if !ok {
		return absent()
	}
	right, ok := toNumber(rightValue)
	if !ok {
		return absent()
	}
	switch {
	case left.kind == numDecimal || right.kind == numDecimal,
		// A decimal is exact and a double beside it is widened to one, so the
		// product keeps every digit instead of rounding to a double.
		left.kind == numBigInt && right.kind == numDouble,
		left.kind == numDouble && right.kind == numBigInt:
		return present(decimalNumber(asDecimal(left).multiply(asDecimal(right))).literal())
	case left.kind == numBigInt || right.kind == numBigInt:
		// A big integer beside a long is multiplied in full: widening the long
		// cannot lose anything, unlike going the other way.
		product := new(big.Int).Mul(asBigInt(left), asBigInt(right))
		return present(bigIntNumber(product).literal())
	case left.kind == numDouble || right.kind == numDouble:
		return present(doubleNumber(left.doubleValue() * right.doubleValue()).literal())
	}
	return present(longNumber(left.longValue() * right.longValue()).literal())
}

// asDecimal is BigDecimal.valueOf for a Double, and new BigDecimal(text) for
// every other number.
func asDecimal(value number) *decimal {
	if value.kind == numDecimal {
		return value.dec
	}
	if value.kind == numDouble {
		parsed, _ := decimalValueOf(value.f)
		return parsed
	}
	parsed, _ := decimalFromText(value.text())
	return parsed
}

// asBigInt widens any number to a BigInteger, through its long value, which is
// what BigInteger.valueOf does for one that does not fit.
func asBigInt(value number) *big.Int {
	if value.kind == numBigInt {
		return new(big.Int).Set(value.big)
	}
	return big.NewInt(value.longValue())
}

// newMultiplyAndRound multiplies after rounding: the digits and the rounding
// mode come first, and only a Double result is rounded at all.
func newMultiplyAndRound() function {
	return listFunction(func(args []any) optional {
		numbers, digits, mode, ok := roundingArguments(args)
		if !ok {
			return absent()
		}
		result := multiplyNumbers(numbers[0], numbers[1])
		return rounded(result, digits, mode)
	})
}

// newDivide divides two numbers. The quotient is always a Double, because a
// division rarely has an exact decimal answer.
func newDivide() function {
	return listFunction(func(args []any) optional {
		if len(args) != 2 {
			return absent()
		}
		return divideNumbers(args[0], args[1])
	})
}

func divideNumbers(leftValue, rightValue any) optional {
	numerator, ok := toNumber(leftValue)
	if !ok {
		return absent()
	}
	denominator, ok := toNumber(rightValue)
	if !ok {
		return absent()
	}
	divisor := denominator.doubleValue()
	if divisor == 0 {
		return absent()
	}
	return present(doubleNumber(numerator.doubleValue() / divisor).literal())
}

// newDivideAndRound divides after rounding, in the same argument layout as
// multiplyAndRound.
func newDivideAndRound() function {
	return listFunction(func(args []any) optional {
		numbers, digits, mode, ok := roundingArguments(args)
		if !ok {
			return absent()
		}
		divided := divideNumbers(numbers[0], numbers[1])
		if !divided.present {
			return absent()
		}
		value, ok := toNumber(divided.value)
		if !ok {
			return absent()
		}
		// new BigDecimal(double) is the exact binary value, which is what the
		// reference implementation rounds here.
		exact, ok := decimalFromDouble(value.f)
		if !ok {
			return absent()
		}
		scaled, ok := exact.setScale(digits, mode)
		if !ok {
			return absent()
		}
		return present(doubleNumber(scaled.doubleValue()).literal())
	})
}

// roundingArguments takes apart the arguments of the two rounding functions: a
// count of digits, an optional rounding mode, and the two numbers.
func roundingArguments(args []any) (numbers []any, digits int, mode roundingMode, ok bool) {
	if len(args) < 3 {
		return nil, 0, 0, false
	}
	digits, ok = integerArgument(args[0])
	if !ok {
		return nil, 0, 0, false
	}
	mode = roundHalfUp
	numbers = args[1:]
	if len(args) > 3 {
		text, isText := args[1].(string)
		if !isText {
			return nil, 0, 0, false
		}
		mode, ok = parseRoundingMode(text)
		if !ok {
			return nil, 0, 0, false
		}
		numbers = args[2:]
	}
	if len(numbers) != 2 {
		// A different count of numbers is a spec the function cannot read; the
		// reference implementation fails the same way, deeper down.
		return nil, 0, 0, false
	}
	return numbers, digits, mode, true
}

// rounded rounds a product, but only when it came out as a Double.
func rounded(result optional, digits int, mode roundingMode) optional {
	if !result.present {
		return result
	}
	value, ok := toNumber(result.value)
	if !ok || value.kind != numDouble {
		return result
	}
	decimals, ok := decimalValueOf(value.f)
	if !ok {
		return absent()
	}
	scaled, ok := decimals.setScale(digits, mode)
	if !ok {
		return absent()
	}
	return present(doubleNumber(scaled.doubleValue()).literal())
}

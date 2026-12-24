package modifier

// stockFunctions are the functions a spec may call after "=". The names are the
// ones the reference implementation registers, so a spec written for JOLT reads
// the same here.
var stockFunctions = map[string]function{
	"toLower":    newToLower(),
	"toUpper":    newToUpper(),
	"concat":     newConcat(),
	"join":       newJoin(),
	"split":      newSplit(),
	"substring":  newSubstring(),
	"trim":       newTrim(),
	"leftPad":    newLeftPad(),
	"rightPad":   newRightPad(),
	"replace":    newReplace(),
	"replaceAll": newReplaceAll(),

	"min":              newMin(),
	"max":              newMax(),
	"abs":              newAbs(),
	"avg":              newAvg(),
	"intSum":           newIntSum(),
	"doubleSum":        newDoubleSum(),
	"longSum":          newLongSum(),
	"intSubtract":      newIntSubtract(),
	"doubleSubtract":   newDoubleSubtract(),
	"longSubtract":     newLongSubtract(),
	"divide":           newDivide(),
	"divideAndRound":   newDivideAndRound(),
	"multiply":         newMultiply(),
	"multiplyAndRound": newMultiplyAndRound(),

	"toInteger": newToInteger(),
	"toDouble":  newToDouble(),
	"toLong":    newToLong(),
	"toBoolean": newToBoolean(),
	"toString":  newToString(),
	"size":      newSize(),

	"squashNulls":            newSquashNulls(),
	"recursivelySquashNulls": newRecursivelySquashNulls(),
	"squashDuplicates":       newSquashDuplicates(),

	"noop":      noopFunction,
	"isPresent": isPresentFunction,
	"notNull":   notNullFunction,
	"isNull":    isNullFunction,

	"firstElement": newFirstElement(),
	"lastElement":  newLastElement(),
	"elementAt":    newElementAt(),
	"toList":       newToList(),
	"sort":         newSort(),

	"uuid":           newUUID(),
	"nowEpochMillis": newNowEpochMillis(),
	"now":            newNow(),
	"fromEpochMilli": newFromEpochMilli(),
	"toEpochMilli":   newToEpochMilli(),
	"dateAdd":        newDateAdd(),
	"dateSubstract":  newDateSubstract(),
	"formatDate":     newFormatDate(),
}

// noopFunction writes nothing, which leaves the key as it was.
func noopFunction([]any) optional { return absent() }

// isPresentFunction passes the first argument on, null or not, which turns a
// list of alternatives into "keep the value if the key was there at all".
func isPresentFunction(args []any) optional {
	if len(args) == 0 {
		return absent()
	}
	return present(args[0])
}

// notNullFunction passes the first argument on unless it is null.
func notNullFunction(args []any) optional {
	if len(args) == 0 || args[0] == nil {
		return absent()
	}
	return present(args[0])
}

// isNullFunction passes a null on, and nothing else.
func isNullFunction(args []any) optional {
	if len(args) == 0 || args[0] != nil {
		return absent()
	}
	return present(nil)
}

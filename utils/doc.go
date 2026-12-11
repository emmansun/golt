// Package utils holds the helpers JOLT publishes beside its transformers, so that
// a caller porting from Java finds them where JoltUtils put them.
//
// They operate on the documents golt.Decode produces — golt.Object and
// golt.Array — and a path step is a string for an object member and an int for
// an array index, which is what Java's Map and List keys are.
//
// Where JoltUtils throws, these answer an error instead: ErrNoPath, ErrNilSource
// or ErrUnsupported, so a caller can branch on the kind with errors.Is. The two
// cast overloads are not here — Go has neither erasure nor overloads, so they
// would be the identity function twice.
//
// What the helpers do is measured against the reference implementation, not
// inferred from it: tools/goldengen/UtilsGen calls JoltUtils over a spread of
// documents and paths and writes testdata/utils.jsonl, which TestTheUtilsCorpus
// replays. The reference's own test classes are ported beside it, for the cases
// a corpus record cannot name.
package utils

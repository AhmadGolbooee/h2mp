// Package domain holds pure domain primitives and, from M1 onward, the shared
// domain model. M0 contains placeholder types only; this package has no I/O
// dependencies and no database or transport imports.
package domain

// ID is a placeholder identifier type. M1 will define UUIDv7 semantics.
type ID string

// Version is a placeholder optimistic-concurrency/version counter type.
type Version uint64

// ProblemCode is a stable API/domain error code placeholder.
type ProblemCode string

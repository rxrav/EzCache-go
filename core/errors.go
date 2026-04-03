package core

import "fmt"

// ValidationError is returned for bad command arguments.
type ValidationError struct{ msg string }

func NewValidationError(msg string) *ValidationError { return &ValidationError{msg: msg} }
func (e *ValidationError) Error() string             { return "VALERR " + e.msg }

// WrongTypeError is returned when an operation is applied to the wrong value type.
type WrongTypeError struct{ msg string }

func NewWrongTypeError(msg string) *WrongTypeError { return &WrongTypeError{msg: msg} }
func (e *WrongTypeError) Error() string            { return "WRONGTYPE " + e.msg }

// UnknownCommandError is returned for unrecognised commands.
type UnknownCommandError struct{ msg string }

func NewUnknownCommandError(msg string) *UnknownCommandError { return &UnknownCommandError{msg: msg} }
func (e *UnknownCommandError) Error() string                 { return "UNKCMDERR " + e.msg }

// EzCacheError is a generic server-level error.
type EzCacheError struct{ msg string }

func NewEzCacheError(msg string) *EzCacheError { return &EzCacheError{msg: msg} }
func (e *EzCacheError) Error() string          { return fmt.Sprintf("ERR %s", e.msg) }

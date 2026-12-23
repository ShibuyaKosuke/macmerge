//go:build !darwin

package ui

func newInputMethod() inputMethod { return noInputMethod{} }

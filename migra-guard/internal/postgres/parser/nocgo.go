//go:build !cgo

package parser

// The PostgreSQL parser is C code compiled through cgo. When cgo is disabled
// the build fails anyway; this reference makes the compiler's message say
// why and what to do.
var _ = migraGuardNeedsCgo_SetCGO_ENABLED1AndInstallACCompiler

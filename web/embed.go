// Package web holds files embedded in the Pixelbox binary.
package web

import _ "embed"

// IndexHTML is the playground. The server replaces __REGION__ and __DEPLOYMENT__.
//
//go:embed index.html
var IndexHTML string

// DocsHTML is the Scalar API reference shell.
//
//go:embed docs.html
var DocsHTML []byte

// OpenAPI is the OpenAPI 3.1 document served at /openapi.json.
//
//go:embed openapi.json
var OpenAPI []byte

// SamplePNG is the built-in playground image.
//
//go:embed sample.png
var SamplePNG []byte

// Favicon is a small mark for the playground tab.
//
//go:embed favicon.svg
var Favicon []byte

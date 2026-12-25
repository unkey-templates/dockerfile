// Package web holds files embedded in the Pixelbox binary.
package web

import _ "embed"

// IndexHTML is the web app served at /.
//
//go:embed index.html
var IndexHTML []byte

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

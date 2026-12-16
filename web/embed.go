// Package web holds the frontend (public/) and the API description.
package web

import (
	"embed"
	"io/fs"
)

//go:embed public
var files embed.FS

//go:embed openapi.json
var OpenAPI []byte

// Public returns the files the browser loads.
func Public() fs.FS {
	sub, err := fs.Sub(files, "public")
	if err != nil {
		panic(err)
	}
	return sub
}

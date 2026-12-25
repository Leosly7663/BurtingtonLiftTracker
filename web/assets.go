// Package web embeds the dashboard when it has been built. A Go-only
// checkout can still build the ingestion commands and serve the API.
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var assets embed.FS

func Handler() http.Handler {
	root, err := fs.Sub(assets, "static/dist")
	if err != nil {
		panic(err)
	}
	if _, err := fs.Stat(root, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "Dashboard not built. Run pnpm install and pnpm build in web, then rebuild tracker.", http.StatusServiceUnavailable)
		})
	}
	return http.FileServer(http.FS(root))
}

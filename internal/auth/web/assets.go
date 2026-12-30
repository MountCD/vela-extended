package web

import (
	"fmt"
	"net/http"

	"go.xchunk.org/vela/internal/index"
)

type asset struct {
	data        []byte
	contentType string
	hash        string
}

func loadAssets() (map[string]asset, error) {
	theme, err := index.Load("")
	if err != nil {
		return nil, err
	}
	assets := make(map[string]asset)
	for name, contentType := range map[string]string{"style.css": "text/css; charset=utf-8", "favicon.svg": "image/svg+xml"} {
		item, ok := theme.Asset(name)
		if !ok {
			return nil, fmt.Errorf("account theme missing %s", name)
		}
		assets["/assets/"+name] = asset{data: item.Content, contentType: contentType, hash: item.Hash}
	}
	return assets, nil
}

func (s *server) serveAsset(w http.ResponseWriter, r *http.Request) {
	item := s.assets[r.URL.Path]
	w.Header().Set("Content-Type", item.contentType)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(item.data)
	}
}

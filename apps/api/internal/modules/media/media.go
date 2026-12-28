// Package media stores product photos, in Supabase Storage when configured and
// otherwise in the database.
package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/store"
)

const (
	collection = "media"
	maxBytes   = 2 << 20
)

// Storage keeps a file and returns its public address.
type Storage interface {
	Save(ctx context.Context, name, contentType string, data []byte) (url string, err error)
}

type file struct {
	ContentType string
	Data        []byte
}

// Database is the fallback storage; BaseURL is the public address of the API.
type Database struct {
	DB      store.DB
	BaseURL string
}

// Save implements Storage.
func (d Database) Save(ctx context.Context, name, contentType string, data []byte) (string, error) {
	err := d.DB.Update(ctx, func(tx store.Tx) error {
		return tx.Put(collection, name, "", file{contentType, data})
	})
	return d.BaseURL + "/v1/media/" + name, err
}

// Supabase stores files in a public Supabase Storage bucket.
type Supabase struct{ URL, Key, Bucket string }

func (s Supabase) post(ctx context.Context, path, contentType string, body []byte) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/storage/v1/"+path, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("apikey", s.Key)
	req.Header.Set("Authorization", "Bearer "+s.Key)
	req.Header.Set("Content-Type", contentType)
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = res.Body.Close() }()
	reason, _ := io.ReadAll(io.LimitReader(res.Body, 500))
	return res.StatusCode, string(reason), nil
}

// Save implements Storage, creating the bucket on first use.
func (s Supabase) Save(ctx context.Context, name, contentType string, data []byte) (string, error) {
	path := "object/" + s.Bucket + "/" + name
	status, reason, err := s.post(ctx, path, contentType, data)
	if err == nil && status >= 300 {
		bucket, _ := json.Marshal(map[string]any{"id": s.Bucket, "name": s.Bucket, "public": true})
		if _, _, err = s.post(ctx, "bucket", "application/json", bucket); err == nil {
			status, reason, err = s.post(ctx, path, contentType, data)
		}
	}
	if err == nil && status >= 300 {
		err = fmt.Errorf("storage returned %d: %s", status, reason)
	}
	return s.URL + "/storage/v1/object/public/" + s.Bucket + "/" + name, err
}

// Service exposes upload and download.
type Service struct {
	DB      store.DB
	Storage Storage
	Allow   func(*http.Request) error // only merchants upload
}

var types = []string{"image/jpeg", "image/png", "image/webp"}

// Routes registers the endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/media", httpx.Handle(func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		if err := s.Allow(r); err != nil {
			return 0, nil, err
		}
		var in struct {
			Data string `json:"data_base64"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes*4/3+1024)).Decode(&in) != nil {
			return 0, nil, apperr.Invalid("image absente ou trop lourde (2 Mo au plus)")
		}
		data, err := base64.StdEncoding.DecodeString(in.Data)
		// The type is read from the bytes, never from what the client declares.
		kind := http.DetectContentType(data)
		if err != nil || len(data) > maxBytes || !slices.Contains(types, kind) {
			return 0, nil, apperr.Invalid("envoyez une image JPEG, PNG ou WebP de 2 Mo au plus")
		}
		url, err := s.Storage.Save(r.Context(), ids.Hex(16), kind, data)
		if err != nil {
			slog.Error("image upload failed", "err", err)
			return 0, nil, apperr.New(http.StatusBadGateway, "upload_failed", "envoi de l'image impossible")
		}
		return http.StatusCreated, map[string]string{"url": url}, nil
	}))
	mux.HandleFunc("GET /v1/media/{id}", func(w http.ResponseWriter, r *http.Request) {
		f, err := store.Load[file](r.Context(), s.DB, collection, r.PathValue("id"))
		if err != nil || !slices.Contains(types, f.ContentType) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", f.ContentType)
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		_, _ = w.Write(f.Data)
	})
}

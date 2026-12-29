package dockerupdate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const ExecutorRepository = ImageRepository + "-executor"

// Read the OCI index, not a GitHub tag: a release may predate its image.
func ExecutorRelease(ctx context.Context) (Release, error) {
	const repo = "qiwentaidi/hephaestus-executor"
	get := func(url, token string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Accept", "application/vnd.oci.image.index.v1+json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("GHCR HTTP %d", res.StatusCode)
		}
		return io.ReadAll(io.LimitReader(res.Body, 1<<20))
	}
	raw, err := get("https://ghcr.io/token?service=ghcr.io&scope=repository:"+repo+":pull", "")
	if err != nil {
		return Release{}, err
	}
	var auth struct{ Token string }
	if json.Unmarshal(raw, &auth) != nil || auth.Token == "" {
		return Release{}, errors.New("invalid GHCR response")
	}
	raw, err = get("https://ghcr.io/v2/"+repo+"/manifests/latest", auth.Token)
	if err != nil {
		return Release{}, err
	}
	return executorIndex(raw)
}
func executorIndex(raw []byte) (Release, error) {
	var index struct {
		Annotations map[string]string
		Manifests   []json.RawMessage
	}
	if json.Unmarshal(raw, &index) != nil || len(index.Manifests) == 0 || !ValidVersion(index.Annotations[VersionLabel]) {
		return Release{}, errors.New("invalid executor index")
	}
	date, _, _ := strings.Cut(index.Annotations["org.opencontainers.image.created"], "T")
	return Release{Version: index.Annotations[VersionLabel], ReleaseDate: date, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(raw))}, nil
}

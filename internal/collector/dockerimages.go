package collector

// Daftar semua image Docker untuk menu Docker → Image (baca saja; menghapus
// tetap lewat Pembersih, yang memeriksa ulang aturannya). Sengaja tidak lewat
// /system/df: itu ikut mengukur volume dan bisa lambat.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// DockerImage: CleanImage + ukuran layer yang dipakai bersama image lain
// (Shared, -1 = Docker tidak menghitung). Size - Shared = milik image itu saja.
type DockerImage struct {
	CleanImage
	Shared int64 `json:"shared"`
}

func DockerImages(ctx context.Context, socket string, keep []string) ([]DockerImage, error) {
	ib, err := dockerDo(ctx, socket, http.MethodGet, "/images/json?shared-size=1")
	if err != nil {
		return nil, err
	}
	cb, err := dockerDo(ctx, socket, http.MethodGet, "/containers/json?all=1")
	if err != nil {
		return nil, err
	}
	return parseImages(ib, cb, keep)
}

func parseImages(ib, cb []byte, keep []string) ([]DockerImage, error) {
	var imgs []struct {
		ID         string   `json:"Id"`
		RepoTags   []string `json:"RepoTags"`
		Size       int64    `json:"Size"`
		SharedSize int64    `json:"SharedSize"`
		Created    int64    `json:"Created"`
	}
	var ctrs []struct {
		Names   []string `json:"Names"`
		ImageID string   `json:"ImageID"`
	}
	if err := json.Unmarshal(ib, &imgs); err != nil {
		return nil, fmt.Errorf("daftar image tidak terbaca: %w", err)
	}
	if err := json.Unmarshal(cb, &ctrs); err != nil {
		return nil, fmt.Errorf("daftar container tidak terbaca: %w", err)
	}
	users := map[string][]string{}
	for _, c := range ctrs {
		users[c.ImageID] = append(users[c.ImageID], strings.TrimPrefix(firstOr(c.Names, c.ImageID), "/"))
	}
	out := make([]DockerImage, 0, len(imgs))
	for _, im := range imgs {
		d := DockerImage{CleanImage: CleanImage{ID: im.ID, Size: im.Size, Created: im.Created, UsedBy: users[im.ID]}, Shared: im.SharedSize}
		for _, t := range im.RepoTags {
			if t != "<none>:<none>" {
				d.Tags = append(d.Tags, t)
			}
		}
		sort.Strings(d.Tags)
		sort.Strings(d.UsedBy)
		Classify(&d.CleanImage, keep)
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out, nil
}

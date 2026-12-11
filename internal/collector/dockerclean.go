package collector

// Pembersih bagian Docker. Semua lewat socket Docker yang sudah dipakai
// issboard untuk aksi container — tidak butuh helper root.
//
// Aturan yang ditagih di sini, bukan di UI:
//   - Image yang dipakai container mana pun (yang berhenti juga) tidak pernah
//     dihapus. Docker sendiri juga menolak, tapi pesannya membingungkan.
//   - Image yang cocok dengan pola `clean_keep` (dipakai skrip host: restic,
//     rclone, ...) terkunci, walau tidak ada container yang memakainya.
//   - Volume hanya dihapus kalau yatim (tidak dirujuk container mana pun).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

type CleanImage struct {
	ID      string   `json:"id"`
	Tags    []string `json:"tags"`
	Size    int64    `json:"size"`
	Created int64    `json:"created"`
	UsedBy  []string `json:"used_by,omitempty"`
	Locked  string   `json:"locked,omitempty"` // pola clean_keep yang mengunci
	// Kind: used | locked | rollback (local/*) | dangling | other.
	Kind string `json:"kind"`
}

type CleanVolume struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"` // -1 = Docker tidak menghitung
	Refs    int64  `json:"refs"`
	Created string `json:"created,omitempty"`
	// Anonymous: nama hex 64 karakter — dibuat Docker, bukan oleh orang.
	Anonymous bool `json:"anonymous"`
}

type CleanContainer struct {
	Name   string `json:"name"`
	Image  string `json:"image"`
	Status string `json:"status"`
	Size   int64  `json:"size"`
}

type DockerClean struct {
	Images     []CleanImage     `json:"images"`
	Volumes    []CleanVolume    `json:"volumes"`
	Stopped    []CleanContainer `json:"stopped"`
	BuildCache int64            `json:"build_cache"`
	// BuildReclaim: build cache yang tidak sedang dipakai.
	BuildReclaim int64 `json:"build_reclaim"`
}

// KeepMatch: pola yang mengunci tag ini, atau "". Pola dicocokkan dengan
// repo:tag dan dengan repo saja, jadi `alpine` mengunci semua tag alpine,
// `restic/*` semua repo di bawah restic/, `postgres:*` semua tag postgres.
func KeepMatch(keep []string, tag string) string {
	repo := tag
	if i := strings.LastIndex(tag, ":"); i > strings.LastIndex(tag, "/") {
		repo = tag[:i]
	}
	for _, p := range keep {
		if ok, _ := path.Match(p, tag); ok {
			return p
		}
		if ok, _ := path.Match(p, repo); ok {
			return p
		}
	}
	return ""
}

func DockerCleanInfo(ctx context.Context, socket string, keep []string) (DockerClean, error) {
	// /system/df menghitung ukuran volume — bisa lambat di volume besar.
	cl := dockerClient(socket, 60*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/v1.43/system/df", nil)
	if err != nil {
		return DockerClean{}, err
	}
	resp, err := cl.Do(req)
	if err != nil {
		return DockerClean{}, fmt.Errorf("socket docker %s: %w", socket, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DockerClean{}, fmt.Errorf("docker menjawab %s", resp.Status)
	}
	return parseDF(resp.Body, keep)
}

func parseDF(r io.Reader, keep []string) (DockerClean, error) {
	var raw struct {
		Images []struct {
			ID       string   `json:"Id"`
			RepoTags []string `json:"RepoTags"`
			Size     int64    `json:"Size"`
			Created  int64    `json:"Created"`
		} `json:"Images"`
		Containers []struct {
			Names   []string `json:"Names"`
			Image   string   `json:"Image"`
			ImageID string   `json:"ImageID"`
			State   string   `json:"State"`
			Status  string   `json:"Status"`
			SizeRw  int64    `json:"SizeRw"`
		} `json:"Containers"`
		Volumes []struct {
			Name      string `json:"Name"`
			CreatedAt string `json:"CreatedAt"`
			UsageData *struct {
				Size     int64 `json:"Size"`
				RefCount int64 `json:"RefCount"`
			} `json:"UsageData"`
		} `json:"Volumes"`
		BuildCache []struct {
			Size  int64 `json:"Size"`
			InUse bool  `json:"InUse"`
		} `json:"BuildCache"`
	}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return DockerClean{}, fmt.Errorf("jawaban docker tidak terbaca: %w", err)
	}

	var out DockerClean
	users := map[string][]string{}
	for _, c := range raw.Containers {
		name := strings.TrimPrefix(firstOr(c.Names, c.ImageID), "/")
		users[c.ImageID] = append(users[c.ImageID], name)
		switch strings.ToLower(c.State) {
		case "exited", "created", "dead":
			out.Stopped = append(out.Stopped, CleanContainer{Name: name, Image: c.Image, Status: c.Status, Size: c.SizeRw})
		}
	}
	for _, im := range raw.Images {
		ci := CleanImage{ID: im.ID, Size: im.Size, Created: im.Created, UsedBy: users[im.ID]}
		for _, t := range im.RepoTags {
			if t != "<none>:<none>" {
				ci.Tags = append(ci.Tags, t)
			}
		}
		sort.Strings(ci.Tags)
		Classify(&ci, keep)
		out.Images = append(out.Images, ci)
	}
	sort.Slice(out.Images, func(i, j int) bool {
		a, b := out.Images[i], out.Images[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return firstOr(a.Tags, a.ID) < firstOr(b.Tags, b.ID)
	})
	for _, v := range raw.Volumes {
		cv := CleanVolume{Name: v.Name, Size: -1, Created: v.CreatedAt, Anonymous: isHex64(v.Name)}
		if v.UsageData != nil {
			cv.Size, cv.Refs = v.UsageData.Size, v.UsageData.RefCount
		}
		out.Volumes = append(out.Volumes, cv)
	}
	sort.Slice(out.Volumes, func(i, j int) bool { return out.Volumes[i].Name < out.Volumes[j].Name })
	for _, b := range raw.BuildCache {
		out.BuildCache += b.Size
		if !b.InUse {
			out.BuildReclaim += b.Size
		}
	}
	return out, nil
}

// Classify mengisi Locked dan Kind dari Tags dan UsedBy.
func Classify(ci *CleanImage, keep []string) {
	ci.Locked = ""
	for _, t := range ci.Tags {
		if p := KeepMatch(keep, t); p != "" {
			ci.Locked = p
			break
		}
	}
	switch {
	case len(ci.UsedBy) > 0:
		ci.Kind = "used"
	case ci.Locked != "":
		ci.Kind = "locked"
	case len(ci.Tags) == 0:
		ci.Kind = "dangling"
	case allPrefixed(ci.Tags, "local/"):
		ci.Kind = "rollback"
	default:
		ci.Kind = "other"
	}
}

func firstOr(s []string, def string) string {
	if len(s) > 0 {
		return s[0]
	}
	return def
}

func allPrefixed(tags []string, p string) bool {
	for _, t := range tags {
		if !strings.HasPrefix(t, p) {
			return false
		}
	}
	return len(tags) > 0
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// dockerDo mengirim satu permintaan dan mengembalikan badan jawabannya, atau
// pesan error Docker sendiri.
func dockerDo(ctx context.Context, socket, method, p string) ([]byte, error) {
	cl := dockerClient(socket, 120*time.Second)
	req, err := http.NewRequestWithContext(ctx, method, "http://docker/v1.43"+p, nil)
	if err != nil {
		return nil, err
	}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, fmt.Errorf("socket docker %s: %w", socket, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 == 2 {
		return body, nil
	}
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil && e.Message != "" {
		return nil, fmt.Errorf("docker: %s", e.Message)
	}
	return nil, fmt.Errorf("docker menjawab %s", resp.Status)
}

// RemoveImage menghapus image lewat tiap tag-nya (menghapus lewat ID ditolak
// Docker kalau image punya lebih dari satu tag), atau lewat ID kalau tanpa tag.
// force=0 selalu: kalau ternyata ada container yang memakainya, Docker menolak.
func RemoveImage(ctx context.Context, socket string, im CleanImage) error {
	refs := im.Tags
	if len(refs) == 0 {
		refs = []string{im.ID}
	}
	for _, ref := range refs {
		if _, err := dockerDo(ctx, socket, http.MethodDelete, "/images/"+url.PathEscape(ref)+"?force=0&noprune=0"); err != nil {
			return err
		}
	}
	return nil
}

func RemoveVolume(ctx context.Context, socket, name string) error {
	_, err := dockerDo(ctx, socket, http.MethodDelete, "/volumes/"+url.PathEscape(name)+"?force=0")
	return err
}

// Prune: "images" (dangling saja), "containers" (yang berhenti), "build".
// Mengembalikan byte yang dibebaskan menurut Docker.
func Prune(ctx context.Context, socket, what string) (int64, error) {
	p := map[string]string{
		"images":     "/images/prune?filters=" + url.QueryEscape(`{"dangling":["true"]}`),
		"containers": "/containers/prune",
		"build":      "/build/prune",
	}[what]
	if p == "" {
		return 0, fmt.Errorf("prune tidak dikenal: %q", what)
	}
	body, err := dockerDo(ctx, socket, http.MethodPost, p)
	if err != nil {
		return 0, err
	}
	var r struct {
		SpaceReclaimed int64 `json:"SpaceReclaimed"`
	}
	_ = json.Unmarshal(body, &r)
	return r.SpaceReclaimed, nil
}

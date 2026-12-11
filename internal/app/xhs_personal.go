package app

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"douyin/internal/plugin"
)

var xhsProfilePath = regexp.MustCompile("(?i)^/(?:[a-z]{2}(?:-[a-z]{2,4})?/)?user/profile/([a-f0-9]{24})/?$")
var xhsSharedProfileURL = regexp.MustCompile(`(?i)https?://[^\s\p{Han}<>"'，。、！？（）【】]+`)
var xhsShortProfilePath = regexp.MustCompile(`^/m/[A-Za-z0-9_-]+/?$`)

func xhsProfileID(raw string) string {
	if !xhsSiteURL(raw) {
		return ""
	}
	u, _ := url.Parse(raw)
	if u.Hostname() == "xhslink.com" || u.Hostname() == "xhslink.cn" {
		return ""
	}
	if m := xhsProfilePath.FindStringSubmatch(u.EscapedPath()); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// Accept complete share messages, but persist only the selected public link.
func xhsProfileLinkFromText(input string) string {
	for _, raw := range xhsSharedProfileURL.FindAllString(input, -1) {
		u, err := url.Parse(strings.TrimRight(raw, ".,!)];"))
		if err != nil || u.User != nil || u.Port() != "" {
			continue
		}
		short := (strings.EqualFold(u.Hostname(), "xhslink.com") || strings.EqualFold(u.Hostname(), "xhslink.cn")) && xhsShortProfilePath.MatchString(u.EscapedPath())
		if short && u.Scheme == "http" {
			u.Scheme = "https"
		}
		u.Fragment = ""
		link := u.String()
		if xhsSiteURL(link) && (short || xhsProfileID(link) != "") {
			return link
		}
	}
	return ""
}

type xhsPersonalData struct {
	Following []plugin.CatalogCard `json:"following,omitempty"`
	Saved     []plugin.CatalogCard `json:"saved,omitempty"`
	Profile   string               `json:"profile,omitempty"`
}

// Accessed on the app's UI loop, alongside the plugin page stack.
type xhsPersonalStore struct {
	path          string
	data          xhsPersonalData
	loadErr       error
	followVersion uint64
}

func (a *app) xhsPersonal(p *pluginApp) *xhsPersonalStore {
	if p.personal == nil {
		s := &xhsPersonalStore{}
		if a.settingsFile != "" {
			s.path = filepath.Join(filepath.Dir(a.settingsFile), "xiaohongshu-personal.json")
			b, err := os.ReadFile(s.path)
			switch {
			case err == nil:
				s.loadErr = json.Unmarshal(b, &s.data)
			case !errors.Is(err, os.ErrNotExist):
				s.loadErr = err
			}
		}
		p.personal = s
	}
	return p.personal
}

func (s *xhsPersonalStore) write(next xhsPersonalData) error {
	if s.loadErr != nil {
		return s.loadErr
	}
	if s.path != "" {
		b, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := writePortableFileAtomic(s.path, b, 0o600); err != nil {
			return err
		}
	}
	s.data = next
	return nil
}

func xhsSavedID(c plugin.CatalogCard) string {
	u, err := url.Parse(c.ID)
	if err != nil || !xhsSiteURL(c.ID) {
		return ""
	}
	if m := xhsNotePath.FindStringSubmatch(u.EscapedPath()); m != nil {
		return strings.ToLower(m[1])
	}
	if u.Hostname() == "xhslink.com" || u.Hostname() == "xhslink.cn" {
		return u.Hostname() + u.EscapedPath()
	}
	return ""
}

func xhsFollowID(c plugin.CatalogCard) string { return xhsProfileID(c.AuthorURL) }

func xhsCardIndex(cards []plugin.CatalogCard, key string, id func(plugin.CatalogCard) string) int {
	if key == "" {
		return -1
	}
	return slices.IndexFunc(cards, func(c plugin.CatalogCard) bool { return id(c) == key })
}

func toggleXHSCard(cards []plugin.CatalogCard, c plugin.CatalogCard, id func(plugin.CatalogCard) string) ([]plugin.CatalogCard, error) {
	key := id(c)
	if key == "" {
		return nil, errors.New("missing public RedNote link")
	}
	if i := xhsCardIndex(cards, key, id); i >= 0 {
		return slices.Delete(slices.Clone(cards), i, i+1), nil
	}
	return append([]plugin.CatalogCard{c}, cards...), nil
}

func (s *xhsPersonalStore) IsFollowing(c plugin.CatalogCard) bool {
	return xhsCardIndex(s.data.Following, xhsFollowID(c), xhsFollowID) >= 0
}
func (s *xhsPersonalStore) IsSaved(c plugin.CatalogCard) bool {
	return xhsCardIndex(s.data.Saved, xhsSavedID(c), xhsSavedID) >= 0
}
func (s *xhsPersonalStore) ToggleFollow(c plugin.CatalogCard) error {
	next := s.data
	cards, err := toggleXHSCard(next.Following, c, xhsFollowID)
	if err != nil {
		return err
	}
	next.Following = cards
	if err := s.write(next); err != nil {
		return err
	}
	s.followVersion++
	return nil
}
func (s *xhsPersonalStore) ToggleSaved(c plugin.CatalogCard) error {
	next := s.data
	cards, err := toggleXHSCard(next.Saved, c, xhsSavedID)
	if err != nil {
		return err
	}
	next.Saved = cards
	return s.write(next)
}
func (s *xhsPersonalStore) Following() []plugin.CatalogCard { return slices.Clone(s.data.Following) }
func (s *xhsPersonalStore) Saved() []plugin.CatalogCard     { return slices.Clone(s.data.Saved) }
func (s *xhsPersonalStore) ProfileURL() string              { return s.data.Profile }
func (s *xhsPersonalStore) SetProfileURL(raw string) error {
	next := s.data
	next.Profile = xhsProfileLinkFromText(raw)
	if strings.TrimSpace(raw) != "" && next.Profile == "" {
		return errors.New("invalid public RedNote profile")
	}
	return s.write(next)
}

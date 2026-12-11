package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
)

var xhsNotePath = regexp.MustCompile(`(?i)(?:^|/)(?:explore|search_result|discovery/item|user/profile/[0-9a-f]{24})/([0-9a-f]{24})/?$`)

func xhsMediaKind(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if !strings.HasSuffix(h, ".rednotecdn.com") && !strings.HasSuffix(h, ".xhscdn.com") {
		return ""
	}
	switch {
	case strings.HasSuffix(strings.ToLower(u.Path), ".mp4"):
		return "mp4"
	case strings.HasSuffix(strings.ToLower(u.Path), ".m3u8"):
		return "hls"
	default:
		return ""
	}
}

func xhsPublicImageURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Port() != "" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if !strings.HasSuffix(h, ".rednotecdn.com") && !strings.HasSuffix(h, ".xhscdn.com") {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}

func xhsCoverRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || req.URL.Scheme != "https" || xhsPublicImageURL(req.URL.String()) == "" {
		return http.ErrUseLastResponse
	}
	return nil
}

type xhsArticle struct {
	Title       string
	Author      string
	AuthorURL   string
	Description string
	Images      []string
	Video       string
	URL         string
}

func (a *app) xhsPublicStream(ctx context.Context, raw string) (plugin.ResolvedStream, xhsArticle, error) {
	article, err := a.xhsPublicMetadata(ctx, raw, true)
	if err != nil {
		return plugin.ResolvedStream{}, article, err
	}
	at, _ := url.Parse(article.URL)
	return plugin.ResolvedStream{StreamURL: article.Video, URLKind: xhsMediaKind(article.Video), ProviderID: xhsPluginID, EpisodeID: raw, EpisodeToken: raw, Headers: map[string]string{"Referer": at.Scheme + "://" + at.Host + "/"}}, article, nil
}

func (a *app) xhsPublicArticle(ctx context.Context, raw string) (xhsArticle, error) {
	return a.xhsPublicMetadata(ctx, raw, false)
}

// Read only the selected public note's own Open Graph tags and published article text.
func (a *app) xhsPublicMetadata(ctx context.Context, raw string, wantVideo bool) (xhsArticle, error) {
	var empty xhsArticle
	unavailable := errors.New("这篇笔记未公开可播放的视频")
	if !wantVideo {
		unavailable = errors.New("这篇笔记暂时无法读取")
	}
	if a.win == nil || !xhsSiteURL(raw) {
		return empty, unavailable
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return empty, unavailable
	}
	expected := xhsNotePath.FindStringSubmatch(u.Path)
	if len(expected) == 0 && u.Hostname() != "xhslink.com" && u.Hostname() != "xhslink.cn" {
		return empty, unavailable
	}

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	v, err := a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: mygo.PageOptions{
		Untrusted: true, Session: mygo.NewEphemeralSession(),
	}})
	if err != nil {
		return empty, err
	}
	defer v.Destroy()
	p := v.Page()
	p.SetAudioMuted(true)
	loaded := make(chan struct{}, 1)
	blocked := make(chan struct{}, 1)
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL != "about:blank" && !xhsSiteURL(e.URL) {
			e.PreventDefault()
		}
	})
	ready := func() {
		select {
		case loaded <- struct{}{}:
		default:
		}
	}
	p.OnDidNavigate(func(raw string) {
		current, err := url.Parse(raw)
		if err == nil && strings.Contains(current.Path, "/website-login/") {
			select {
			case blocked <- struct{}{}:
			default:
			}
			return
		}
		ready()
	})
	p.OnDOMReady(ready)
	p.OnDidFinishLoad(ready)
	if err := p.LoadURL(raw); err != nil {
		return empty, err
	}
	// Limit requests to the selected post. Navigating away cancels the caller's context.
	const readHead = `(() => {
 const tags = (key) => [...document.head.querySelectorAll('meta[name="'+key+'"],meta[property="'+key+'"]')].map(m => m.content).filter(Boolean);
 const video = tags('og:video:secure_url')[0] || tags('og:video:url')[0] || tags('og:video')[0] || '';
 const title = tags('og:title')[0] || '';
 if (!video && !title) return '';
 let description = tags('og:description')[0] || tags('description')[0] || '';
 const profileURL = (href) => {
   if (typeof href !== 'string' || !href) return '';
   try {
     const u = new URL(href, location.href);
     return /^https:$/.test(u.protocol) && /^(?:www\.)?(?:rednote|xiaohongshu)\.com$/i.test(u.hostname) && /^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?user\/profile\/[a-f0-9]{24}\/?$/i.test(u.pathname) ? u.href : '';
   } catch { return ''; }
 };
 let author = tags('author')[0] || '';
 let authorURL = tags('article:author').map(profileURL).find(Boolean) || '';
 for (const s of document.head.querySelectorAll('script[type="application/ld+json"]')) {
   try {
    const node = JSON.parse(s.textContent);
    const nodes = Array.isArray(node) ? node : [node, ...(Array.isArray(node?.['@graph']) ? node['@graph'] : [])];
    const article = nodes.find(x => ['Article','SocialMediaPosting','BlogPosting','VideoObject'].includes(x?.['@type']));
    if (typeof article?.articleBody === 'string') description = article.articleBody;
    const person = Array.isArray(article?.author) ? article.author[0] : article?.author;
    if (typeof person?.name === 'string') author = person.name;
    if (!authorURL) authorURL = profileURL(person?.url) || profileURL(person?.['@id']);
   } catch {}
 }
 if (!authorURL) {
   const bylines = document.querySelectorAll('article header a[rel~="author"],#noteContainer .author-wrapper .info a[href],#noteContainer .author-container a.name[href],.note-detail .author-wrapper .info a[href]');
   for (const byline of bylines) {
     authorURL = profileURL(byline.getAttribute('href'));
     if (authorURL) { if (!author) author = byline.textContent.trim(); break; }
   }
 }
 return JSON.stringify({URL:location.href, title:title.slice(0,400), video, description:description.slice(0,30000), author:author.slice(0,150), authorURL, images:[...new Set(tags('og:image'))].slice(0,40)});
})()`

	for {
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case <-blocked:
			return empty, unavailable
		case <-loaded:
		}
		active := p.URL()
		if !xhsSiteURL(active) {
			continue
		}
		at, err := url.Parse(active)
		if err != nil {
			continue
		}
		note := xhsNotePath.FindStringSubmatch(at.Path)
		if len(note) == 0 || (len(expected) > 0 && !strings.EqualFold(expected[1], note[1])) {
			continue
		}
		value, err := p.EvalContext(ctx, readHead)
		if err != nil {
			continue
		}
		result, _ := value.(string)
		var article xhsArticle
		if result == "" || json.Unmarshal([]byte(result), &article) != nil || article.URL != active {
			continue
		}
		if xhsProfileID(article.AuthorURL) == "" {
			article.AuthorURL = ""
		}
		if wantVideo && xhsMediaKind(article.Video) == "" {
			continue
		}
		images := article.Images[:0]
		for _, rawImage := range article.Images {
			if img := xhsPublicImageURL(rawImage); img != "" {
				images = append(images, img)
			}
		}
		article.Images = images
		return article, nil
	}
}

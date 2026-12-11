package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type xhsWebAccount struct {
	Status, SelfURL, Name, Avatar string
}

func xhsReadWebAccount(parent context.Context, view *mygo.WebView) (xhsWebAccount, bool) {
	ctx, cancel := context.WithTimeout(parent, 900*time.Millisecond)
	defer cancel()
	r, err := view.Page().EvalContext(ctx, "JSON.stringify("+xhsWebAccountIdentityJS+")")
	var result struct{ Status, URL, Name, Avatar string }
	s, ok := r.(string)
	if err != nil || !ok || len(s) > 4096 || json.Unmarshal([]byte(s), &result) != nil {
		return xhsWebAccount{}, false
	}
	if result.Status == "ready" && xhsFollowOrigin(result.URL) && xhsProfileID(result.URL) != "" {
		return xhsWebAccount{Status: "signedin", SelfURL: result.URL, Name: strings.TrimSpace(result.Name), Avatar: xhsPublicImageURL(result.Avatar)}, true
	}
	return xhsWebAccount{Status: "guest"}, result.Status == "signin"
}

func (a *app) xhsWebAccountChanged(p *pluginApp, who xhsWebAccount) {
	s, f := &p.xhsWeb, &p.xhsAccountFeed
	if who.Status != "signedin" && who.Status != "guest" {
		return
	}
	id := xhsProfileID(who.SelfURL)
	if who.Status == "signedin" && id == "" {
		return
	}
	if who.Avatar == "" && id != "" && id == xhsProfileID(s.account.SelfURL) {
		who.Avatar = s.account.Avatar
	}
	if who.Name == "" && id != "" && id == xhsProfileID(s.account.SelfURL) {
		who.Name = s.account.Name
	}
	if f.selfID != "" && f.selfID != id || f.warmOwner != "" && f.warmOwner != id ||
		who.Status == "guest" && f.cancel != nil && f.warmOwner == "" || who.Status == "signedin" && s.account.Status == "guest" && f.status == "signin" {
		show := f.open || f.noteURL != ""
		f.clear()
		if show {
			f.open, f.status = true, "changed"
			if who.Status == "guest" {
				f.status = "signin"
			}
			a.xhsWebSuspend(p)
			xhsWebSelect(p, "following")
		}
	}
	prev := s.account
	s.account = who
	if p.xhsNativeSocial() {
		a.xhsLiveAccountChanged(p, prev, who)
	}
	if p.xhsNativeDiscoveryEnabled() {
		a.xhsDiscoveryAccountChanged(p, prev, who)
		a.xhsWarmFollowing(p)
	}
}

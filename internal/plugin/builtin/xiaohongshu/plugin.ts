declare const host: {
  config(): { baseUrl: string };
  nowMillis(): number;
  randomHex(bytes: number): string;
  sha256Hex(text: string): string;
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null): void;
};

const site = "https://www.rednote.com";
const loginMessage = "小红书限制了这次访问，插件未获得读取权限。";

type Card = {
  id: string;
  work_id?: string;
  title: string;
  remarks: string;
  poster_url: string;
  content_kind: "gallery" | "video";
  playable: boolean;
};

function noteURL(raw: string): string {
  try {
    const u = new URL(raw);
    if (!/^https?:$/.test(u.protocol) || u.username || u.password || u.port) return "";
    if (u.hostname !== "www.rednote.com" ||
        !/^\/(?:[a-z]{2}(?:-[a-z]{2})?\/)?(?:explore|discovery\/item|user\/profile\/[0-9a-f]{24})\/[0-9a-f]{24}\/?$/i.test(u.pathname)) return "";
    u.protocol = "https:";
    u.hash = "";
    return u.toString();
  } catch {
    return "";
  }
}

function mediaURL(raw: string): string {
  if (!raw || typeof raw !== "string") return "";
  try {
    const u = new URL(raw.startsWith("//") ? "https:" + raw : raw);
    if (!/^https?:$/.test(u.protocol) || u.username || u.password || u.port ||
        !/\.(xhscdn\.com|rednotecdn\.com|xiaohongshu\.com)$/.test(u.hostname)) return "";
    u.protocol = "https:";
    return u.toString();
  } catch {
    return "";
  }
}

function photoURL(photo: any): string {
  const options = photo?.infoList ?? photo?.info_list;
  const originals = Array.isArray(options) ? options.filter(item =>
    (item?.imageScene ?? item?.image_scene) === "WB_DFT").map(item => item.url) : [];
  for (const raw of [photo?.urlDefault, photo?.url_default, ...originals, photo?.urlSizeLarge,
    photo?.url_size_large, photo?.url, typeof photo === "string" ? photo : ""]) {
    const url = mediaURL(raw);
    if (url && !/_prv_|!.*_prv\b/i.test(url)) return url;
  }
  return "";
}

function noteImages(note: any): any[] {
  const items = note?.imageList ?? note?.image_list;
  return Array.isArray(items) ? items : [];
}

function imageDimension(value: unknown): number {
  const pixels = Math.round(Number(value));
  return pixels > 0 && pixels <= 0x7fffffff ? pixels : 0;
}

// Parse inert page data once. Never execute page JavaScript. Keep quoted
// text intact when normalizing the site's serialized empty values.
function pageState(html: string) {
  const marker = html.indexOf("window.__INITIAL_STATE__");
  if (marker < 0) return;
  const start = html.indexOf("{", marker);
  const end = html.indexOf("</script>", marker);
  if (start < 0 || end < start) return;
  const json = html.slice(start, end).trim().replace(/;$/, "");
  const clean = json.replace(/"(?:[^"\\]|\\.)*"|\bundefined\b|\bnew (?:Set|Map)\(\[\]\)/g,
    token => token[0] === '"' ? token : "null");
  try { return JSON.parse(clean); } catch { return; }
}

function decode(text: string): string {
  return text.replace(/&amp;/g, "&").replace(/&quot;/g, '"').replace(/&#39;/g, "'")
    .replace(/&lt;/g, "<").replace(/&gt;/g, ">").trim();
}

async function page(url: string): Promise<string> {
  const check = host.kvGet("accountCheck");
  // A note can redirect to a full feed. Avoid downloading and parsing
  // that unrelated page. Accept one canonical link for the same note.
  const id = noteURL(url) && new URL(url).pathname.split("/").filter(Boolean).pop();
  const headers = {Accept: "text/html"};
  let response = await fetch(url, {headers, redirect: id ? "manual" : "follow"});
  if (id && response.status >= 300 && response.status < 400) {
    if (check !== host.kvGet("accountCheck")) throw new Error("账号状态已更新");
    const target = new URL(response.headers.get("location") || "/", url);
    if (/\/(?:website-login|login)(?:\/|$)/.test(target.pathname)) throw new Error(loginMessage);
    const canonical = noteURL(target.href);
    if (!canonical || canonical === url || target.pathname.split("/").filter(Boolean).pop() !== id) {
      throw new Error("小红书未返回这篇笔记，请返回发现选择其他笔记");
    }
    response = await fetch(canonical, {headers, redirect: "manual"});
  }
  // A stale denial must not trigger search fallback on the new account.
  if (check !== host.kvGet("accountCheck")) throw new Error("账号状态已更新");
  if (response.status === 401 || response.status === 403 || /\/(?:website-login|login)(?:\/|[?#]|$)/.test(response.url)) {
    throw new Error(loginMessage);
  }
  if (!response.ok) throw new Error("小红书请求失败（" + response.status + "）");
  const body = await response.text();
  if (check !== host.kvGet("accountCheck")) throw new Error("账号状态已更新");
  return body;
}

// Use only the current account returned to this plugin's own request.
// A visible browser login and the author of a feed card are not proof.
function accountFromPage(user: any) {
  if (user?.loggedIn === false) return {signed_in: false, is_guest: true};
  const profile = user?.userInfo;
  const id = typeof profile?.userId === "string" ? profile.userId.trim() : "";
  if (user?.loggedIn !== true || !id) throw new Error("无法确认插件登录状态");
  const nickname = profile.nickname || profile.nickName;
  return {signed_in: true, user_id: id, nickname: typeof nickname === "string" ? nickname : ""};
}

export async function authStatus() {
  const check = host.randomHex(12);
  host.kvSet("accountCheck", check);
  for (const key of ["firstPage", "recent", "pending"]) host.kvSet(key, null);
  try {
    const html = await page(site + "/zh");
    const state = pageState(html);
    const account = accountFromPage(state?.user);
    const owner = account.user_id ? host.sha256Hex(account.user_id) : "guest";
    const saved = JSON.parse(host.kvGet("feed") || "null");
    // A cancelled login leaves the visible feed in place. Resume deduplication
    // only after the current request confirms the same viewer.
    const previous = saved?.owner === owner ? saved.cards : [];
    const cards = previous.length ? [] : feedCards(html, "feed", state);
    const feed = JSON.stringify({owner, check, cards: previous});
    if (check !== host.kvGet("accountCheck")) throw new Error("账号状态已更新");
    host.kvSet("feed", feed);
    if (cards.length) {
      host.kvSet("firstPage", JSON.stringify({cards, check, base: host.config().baseUrl, until: host.nowMillis() + 15000}));
    }
    return account;
  } catch (err) {
    if (check === host.kvGet("accountCheck")) host.kvSet("feed", null);
    throw err;
  }
}

function feedCards(html: string, section: "feed" | "search", state = pageState(html)): Card[] {
  const rows = state?.[section]?.feeds;
  if (!Array.isArray(rows)) return [];
  const links = new Map<string,string>();
  const anchors = html.match(/<a\b[^>]*\bhref=["'][^"']+["']/gi) || [];
  for (const anchor of anchors) {
    const match = /\bhref=["']([^"']*\/(?:explore|discovery\/item)\/([0-9a-f]{24})\/?(?:\?[^"']*)?)["']/i.exec(anchor);
    if (!match) continue;
    const [_, href, id] = match;
    const prev = links.get(id);
    if (prev && (prev.includes("xsec_token=") || !href.includes("xsec_token="))) continue;
    const url = noteURL(decode(href.startsWith("/") ? site + href : href));
    if (url && new URL(url).pathname.split("/").filter(Boolean).pop() === id) links.set(id, url);
  }
  const cards: Card[] = [];
  for (const row of rows) {
    const note = row?.noteCard ?? row?.note_card;
    const workID = row?.id || note?.noteId || note?.note_id;
    const id = links.get(workID);
    if (!id || !note) continue;
    const {content_kind, playable} = noteMedia(note);
    const author = note.user?.nickName || note.user?.nickname || "";
    cards.push({id, work_id: workID, title: note.displayTitle || note.display_title || note.title || author || "小红书笔记",
      remarks: author, poster_url: photoURL(note.cover) || photoURL(noteImages(note)[0]),
      content_kind, playable});
  }
  return cards;
}

function savedFeed(): {owner?: string; cards: Card[]} {
  const saved = JSON.parse(host.kvGet("feed") || "null");
  return saved && saved.check === host.kvGet("accountCheck") ? saved : {cards: []};
}

async function discovery(append = false): Promise<Card[]> {
  const check = host.kvGet("accountCheck");
  const pending = host.kvGet("firstPage");
  host.kvSet("firstPage", null);
  const first = !append && pending ? JSON.parse(pending) : undefined;
  const cards: Card[] = first && first.check === check && first.base === host.config().baseUrl && first.until >= host.nowMillis()
    ? first.cards : feedCards(await page(site + "/zh"), "feed");
  if (!cards.length) throw new Error("小红书暂未提供可浏览的发现内容");
  // The public page rotates recommendations without a server-side cursor.
  // Compare note IDs, since links to the same post can have different queries.
  const saved = savedFeed();
  const previous = append ? saved.cards : [];
  const seen = new Set(previous.map(c => c.work_id));
  const fresh = cards.filter(card => {
    if (seen.has(card.work_id)) return false;
    seen.add(card.work_id);
    return true;
  });
  if (check !== host.kvGet("accountCheck")) throw new Error("账号状态已更新");
  if (fresh.length) {
    host.kvSet("feed", JSON.stringify({owner: saved.owner, check, cards: previous.concat(fresh).slice(-350)}));
  }
  return fresh;
}

export async function homeFeed(cursor: string) {
  const cards = await discovery(!!cursor);
  if (!cards.length) return {sections: [], has_more: false};
  return {sections: [{id: "discovery-" + cards[0].work_id, title: "发现", cards}],
    next_cursor: cards[cards.length - 1].work_id, has_more: true};
}

function metadata(html: string): Record<string,string[]> {
  const data: Record<string,string[]> = {};
  for (const tag of html.match(/<meta\b[^>]*>/gi) || []) {
    const name = /\b(?:property|name)=["']([^"']+)["']/i.exec(tag)?.[1].toLowerCase();
    const content = /\bcontent=(?:"([^"]*)"|'([^']*)')/i.exec(tag);
    if (!name || !content || !/^(og:|author$|description$)/.test(name)) continue;
    if (!data[name]) data[name] = [];
    data[name].push(decode(content[1] || content[2] || ""));
  }
  return data;
}

function videoURL(note: any, meta: Record<string,string[]>): string {
  // Some responses group renditions under opaque names. Prefer a complete
  // MP4, then resolution. A single media segment is not a playable video.
  const stream = note?.video?.media?.stream ?? note?.video?.stream;
  const segment = /\.m4s$/i;
  let best = "", bestRank = -1, bestPixels = 0;
  for (const lines of Object.values(stream || {})) {
    if (!Array.isArray(lines)) continue;
    for (const line of lines) {
      const backups = line?.backupUrls ?? line?.backup_urls;
      for (const raw of [line?.masterUrl, line?.master_url, ...(Array.isArray(backups) ? backups : [])]) {
        const url = mediaURL(raw);
        if (!url) continue;
        const path = new URL(url).pathname;
        if (segment.test(path)) continue;
        const rank = line.format === "mp4" || /\.mp4$/i.test(path) ? 1 : 0;
        const pixels = Number(line.width) * Number(line.height) || 0;
        if (rank > bestRank || (rank === bestRank && pixels > bestPixels)) {
          best = url;
          bestRank = rank;
          bestPixels = pixels;
        }
        break;
      }
    }
  }
  if (best) return best;
  const tag = (key: string) => {
    const value = meta[key] ?? note[key];
    return Array.isArray(value) ? value[0] : value;
  };
  for (const key of ["og:video:secure_url", "og:video:url", "og:video"]) {
    const url = mediaURL(tag(key));
    if (!url) continue;
    const path = new URL(url).pathname;
    if (segment.test(path)) continue;
    if (/\.(mp4|m3u8)$/i.test(path) || tag("og:video:type") === "video/mp4") return url;
  }
  return "";
}

function noteMedia(note: any, meta: Record<string,string[]> = {}) {
  const video = videoURL(note, meta);
  const playable = note.type === "video" || !!video;
  const content_kind: Card["content_kind"] = playable ? "video" : "gallery";
  return {video, content_kind, playable};
}

// Only use the requested entry. A recommendation, preview or error page
// may be returned with HTTP 200 as well.
function selectNote(body: string, url: URL) {
  const slug = url.pathname.split("/").filter(Boolean).pop()!;
  const state = pageState(body);
  const map = state?.note?.noteDetailMap ?? state?.noteDetailMap;
  const note = map?.[slug]?.note;
  if (!note && state?.feed?.feeds?.length) throw new Error("小红书返回了推荐页，请返回发现选择其他笔记");
  if (!note || (note.noteId || note.note_id || slug) !== slug) {
    throw new Error("小红书未返回所选笔记。");
  }
  return {note, meta: metadata(body)};
}

// Detail and playback share the last parsed note across JS workers.
async function readNote(id: string) {
  const url = noteURL(id);
  if (!url) throw new Error("请输入有效的 RedNote 笔记链接");
  const check = host.kvGet("accountCheck");
  const key = JSON.stringify([url, check]);
  // After six seconds a waiter can retry the fetch if the original worker never cleared its slot.
  const until = host.nowMillis() + 6000;
  for (;;) {
    if (host.kvGet("accountCheck") !== check) throw new Error("账号状态已更新");
    const cached = JSON.parse(host.kvGet("recent") || "null");
    if (cached?.key === key && cached.until > host.nowMillis()) {
      if (cached.error) throw new Error(cached.error);
      return cached.value;
    }
    const pending = JSON.parse(host.kvGet("pending") || "null");
    if (pending?.key !== key || pending.until <= host.nowMillis()) break;
    if (host.nowMillis() >= until) throw new Error("笔记加载超时");
    await new Promise(resolve => setTimeout(resolve, 40));
  }
  const owner = JSON.stringify({key, until, id: host.randomHex(8)});
  host.kvSet("pending", owner);
  try {
    const value = await loadNote(url);
    if (check !== host.kvGet("accountCheck")) throw new Error("账号状态已更新");
    if (host.kvGet("pending") === owner)
      host.kvSet("recent", JSON.stringify({key, until: host.nowMillis() + 30000, value}));
    return value;
  } catch (err) {
    if (host.kvGet("pending") === owner) {
      const error = err instanceof Error && err.message.startsWith("小红书") ? err.message : "笔记加载失败";
      host.kvSet("recent", JSON.stringify({key, until: host.nowMillis() + 500, error}));
    }
    throw err;
  } finally {
    if (host.kvGet("pending") === owner) host.kvSet("pending", null);
  }
}

async function loadNote(url: string) {
  const html = await page(url);
  const {note, meta} = selectNote(html, new URL(url));
  const {video, content_kind, playable} = noteMedia(note, meta);
  const images = [];
  if (!playable) {
    for (const item of noteImages(note)) {
      const src = photoURL(item);
      if (src) images.push({url: src, width: imageDimension(item.width), height: imageDimension(item.height)});
    }
    // A social preview can be a cropped cover or even the site's logo.
    // Only count the ordered images returned for the selected note.
    if (!images.length) throw new Error("小红书未返回这篇笔记的图文内容。");
  }
  const card: Card = {
    id: url,
    title: note?.title || meta["og:title"]?.[0]?.replace(/\s*[-|]\s*(小红书|rednote)\s*$/i, "") || "小红书笔记",
    remarks: note?.user?.nickname || note?.user?.nickName || meta.author?.[0] || "",
    poster_url: images[0]?.url || photoURL(noteImages(note)[0]) || photoURL({url: meta["og:image"]?.[0]}),
    content_kind, playable
  };
  const description = note?.desc || meta["og:description"]?.[0] || meta.description?.[0] || "";
  return {card, description, images, video};
}

export async function browseCatalog(query: {query?: string; page?: number; limit?: number}) {
  const q = (query.query || "").trim();
  const pageNo = Math.max(1, query.page || 1);
  const link = q.match(/https?:\/\/[^\s]+/i)?.[0];
  if (link) {
    const {card} = await readNote(link.replace(/[)）】。，]+$/, ""));
    return {cards: pageNo === 1 ? [card] : [], page: pageNo, has_more: false};
  }
  const needle = q.toLowerCase();
  let hits: Card[] = [];
  if (q) {
    try {
      const html = await page(site + "/zh/search_result?keyword=" + encodeURIComponent(q));
      hits = feedCards(html, "search");
    } catch (err) {
      if (!(err instanceof Error) || err.message !== loginMessage) throw err;
    }
  }
  // Public search sometimes returns only a shell. Still allow filtering the visible feed.
  if (!hits.length) {
    const cards = savedFeed().cards;
    const feed = cards.length ? cards : await discovery();
    hits = feed.filter(c => (c.title + " " + c.remarks).toLowerCase().includes(needle));
  }
  const limit = Math.max(1, Math.min(query.limit || 24, 100));
  const start = (pageNo - 1) * limit;
  return {cards: hits.slice(start, start + limit), page: pageNo, has_more: start + limit < hits.length};
}

export async function detail(id: string) {
  const {card, description, images} = await readNote(id);
  return {card, description, images};
}

export async function episodes(id: string, offset: number, limit: number) {
  if (!noteURL(id)) throw new Error("无效的笔记链接");
  const card = savedFeed().cards.find(c => c.id === id && c.playable) ?? (await readNote(id)).card;
  const entries = card.content_kind === "video" ? [{id, token: id, number: 1, title: card.title || "视频"}] : [];
  return {episodes: entries.slice(offset, offset + limit), offset, limit, total_count: entries.length, has_more: false};
}

export async function resolvePlayable(id: string) {
  const {card, video} = await readNote(id);
  if (!video) throw new Error("这条笔记暂未提供可播放的视频地址");
  return {stream_url: video, url_kind: /\.m3u8$/i.test(new URL(video).pathname) ? "m3u8" : "mp4",
    display_name: card.title, episode_id: id, episode_token: id, provider_id: "xiaohongshu"};
}

declare const host: {
  config(): { baseUrl: string };
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null): void;
  storageGet?(key: string): string | undefined;
  storageSet?(key: string, value: string, expected?: string): boolean;
};

type Card = {
  id: string;
  title: string;
  author_url?: string;
  content_kind: "note" | "video" | "share" | "preview";
  remarks: string;
  description: string;
  poster_url: string;
  poster_aspect_ratio?: number;
  playable: boolean;
};

const site = "https://www.rednote.com";
const libraryLimit = 100;
function decodeCards(value: string | undefined): Card[] {
  if (!value) return [];
  try {
    const cards = JSON.parse(value);
    return Array.isArray(cards) ? cards.filter(c => c && typeof c.title === "string" && noteURL(c.id)) : [];
  } catch {
    return [];
  }
}

function storedNotes() {
  return typeof host.storageGet === "function" ? host.storageGet("notes") : host.kvGet("notes");
}

function library(): Card[] {
  return decodeCards(storedNotes());
}

function noteKey(id: string): string {
  const path = new URL(id).pathname;
  const match = /\/([0-9a-f]{24})\/?$/i.exec(path);
  return match ? match[1].toLowerCase() : new URL(id).hostname + path;
}

function saveCard(card: Card) {
  for (let attempt = 0; attempt < 12; attempt++) {
    const previous = storedNotes();
    const cards = [card, ...decodeCards(previous).filter(c => noteKey(c.id) !== noteKey(card.id))].slice(0, libraryLimit);
    const value = JSON.stringify(cards);
    if (typeof host.storageSet !== "function") {
      host.kvSet("notes", value);
      return;
    }
    if (host.storageSet("notes", value, previous)) return;
  }
  throw new Error("笔记库正在更新，请重试");
}

function noteURL(input: string): string {
  try {
    const url = new URL(input);
    if (!/^https?:$/.test(url.protocol) || url.username || url.password || url.port) return "";
    const hostName = url.hostname.toLowerCase();
    const path = url.pathname;
    const short = /^(xhslink\.com|xhslink\.cn)$/.test(hostName) &&
      /^\/(?:[ao]\/)?[A-Za-z0-9_-]+\/?$/.test(path);
    const full = /^(?:www\.)?(xiaohongshu\.com|rednote\.com)$/.test(hostName) &&
      /^\/(?:[a-z]{2}(?:-[a-z]{2})?\/)?(?:explore|discovery\/item|user\/profile\/[0-9a-f]{24})\/[0-9a-f]{24}\/?$/i.test(path);
    if (!short && !full) return "";
    url.protocol = "https:";
    return url.toString();
  } catch {
    return "";
  }
}

// Profiles and notes have distinct paths. A nickname is display text, never an identifier.
function profileURL(input: string, base?: string): string {
  try {
    const url = base ? new URL(input, base) : new URL(input);
    if (!/^https?:$/.test(url.protocol) || url.username || url.password || url.port ||
        !/^(?:www\.)?(xiaohongshu\.com|rednote\.com)$/.test(url.hostname) ||
        !/^\/(?:[a-z]{2}(?:-[a-z]{2})?\/)?user\/profile\/[0-9a-f]{24}\/?$/i.test(url.pathname)) return "";
    url.protocol = "https:";
    return url.toString();
  } catch {
    return "";
  }
}

function shortProfileURL(input: string): string {
  try {
    const u = new URL(input);
    if (!/^https?:$/.test(u.protocol) || u.username || u.password || u.port ||
        !/^(xhslink\.com|xhslink\.cn)$/.test(u.hostname) || !/^\/m\/[A-Za-z0-9_-]+\/?$/.test(u.pathname)) return "";
    u.protocol = "https:";
    return u.toString();
  } catch { return ""; }
}

function requestURL(id: string): string {
  const base = (host.config().baseUrl || site).replace(/\/$/, "");
  if (base === site) return id;
  const url = new URL(id);
  return base + url.pathname + url.search;
}

function textValue(value: string): string {
  return value.replace(/&(#x[\da-f]+|#\d+|amp|apos|quot|lt|gt|nbsp);/gi, (all, key) => {
    const named: Record<string,string> = { amp: "&", apos: "'", quot: '"', lt: "<", gt: ">", nbsp: " " };
    if (key[0] !== "#") return named[key.toLowerCase()] || all;
    const hex = key[1].toLowerCase() === "x";
    const n = parseInt(key.slice(hex ? 2 : 1), hex ? 16 : 10);
    return n > 0 && n <= 0x10ffff ? String.fromCodePoint(n) : all;
  }).trim();
}

// Parse standard schema.org video metadata supplied by publishers for link previews.
function videoObject(html: string): any {
  const scripts = /<script\b[^>]*\btype=["']application\/ld\+json["'][^>]*>([\s\S]*?)<\/script>/gi;
  let script;
  while ((script = scripts.exec(html))) {
    let root;
    try { root = JSON.parse(script[1]); } catch { continue; }
    const queue = Array.isArray(root) ? root.slice() : [root];
    for (let i = 0; i < queue.length && i < 64; i++) {
      const item = queue[i];
      if (!item || typeof item !== "object") continue;
      const type = item["@type"];
      if ((type === "VideoObject" || (Array.isArray(type) && type.includes("VideoObject"))) &&
          typeof item.contentUrl === "string") return item;
      for (const child of [item["@graph"], item.video, item.mainEntity]) {
        if (child) queue.push(...(Array.isArray(child) ? child : [child]));
      }
    }
  }
  return {};
}

function publicMetadata(html: string): Record<string, string> {
  const head = html.split(/<\/head>/i, 1)[0];
  const meta: Record<string, string> = {};
  for (const tag of head.match(/<meta\b(?:[^>"']|"[^"]*"|'[^']*')*>/gi) || []) {
    const attrs: Record<string, string> = {};
    const pattern = /\b(property|name|content)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>]+))/gi;
    let m;
    while ((m = pattern.exec(tag))) attrs[m[1].toLowerCase()] = textValue(m[2] || m[3] || m[4] || "");
    const key = (attrs.property || attrs.name || "").toLowerCase();
    if (/^(og:|article:|author$|description$)/.test(key) && attrs.content && !meta[key]) meta[key] = attrs.content;
  }
  return meta;
}

function cdnURL(raw: string): string {
  try {
    const url = new URL(raw.startsWith("//") ? "https:" + raw : raw);
    if (!/^https?:$/.test(url.protocol) || url.username || url.password || url.port ||
        !/\.(xhscdn\.com|rednotecdn\.com|xiaohongshu\.com)$/.test(url.hostname)) return "";
    url.protocol = "https:";
    return url.toString();
  } catch {
    return "";
  }
}

function fallback(id: string, caption: string): Card {
  const known = library().find(c => noteKey(c.id) === noteKey(id)) || decodeCards(host.kvGet("feed")).find(c => noteKey(c.id) === noteKey(id));
  if (known) return { ...known, id };
  const slug = new URL(id).pathname.split("/").filter(Boolean).pop();
  return { id, title: caption || "分享链接 · " + slug, content_kind: "share", remarks: "",
    description: "", poster_url: "", playable: false };
}

async function readNote(id: string, caption = "") {
  if (!noteURL(id)) throw new Error("请输入小红书笔记分享链接");
  const previous = fallback(id, caption);
  let card = previous;
  let video = "";
  try {
    const response = await fetch(requestURL(id), { headers: { Accept: "text/html" } });
    if (response.ok && !/\/website-login\/|\/login(?:[/?]|$)/i.test(response.url)) {
      const html = await response.text();
      const meta = publicMetadata(html);
      const structured = videoObject(html);
      const title = String(meta["og:title"] || structured.name || "").replace(/\s*[-|]\s*(小红书|rednote)\s*$/i, "").trim();
      const candidate = cdnURL(meta["og:video:secure_url"] || meta["og:video:url"] ||
        meta["og:video"] || structured.contentUrl || "");
      if (candidate && (/\.(mp4|m3u8)(?:$|[?#])/i.test(candidate) ||
          meta["og:video:type"] === "video/mp4" || structured.contentUrl === candidate)) video = candidate;
      if ((title && !/^(小红书|rednote|登录|log in|sign in)$/i.test(title)) || video) {
        const thumb = Array.isArray(structured.thumbnailUrl) ? structured.thumbnailUrl[0] : structured.thumbnailUrl;
        const author = meta.author || meta["og:author"] || structured.author?.name || previous.remarks;
        card = {
          id, author_url: profileURL(structured.author?.url || meta["article:author"] || "", id) || previous.author_url,
          title: (title || previous.title).slice(0, 220), remarks: String(author).slice(0, 100),
          poster_url: cdnURL(meta["og:image:secure_url"] || meta["og:image"] || thumb || "") || previous.poster_url,
          description: String(meta["og:description"] || meta.description || structured.description || "").slice(0, 1600),
          content_kind: video || previous.playable ? "video" : "note", playable: !!video || previous.playable,
        };
      }
    }
  } catch {
    // Keep the supplied share and caption when the public page has no usable preview.
  }
  return { card, video };
}

// Use only the same links, play badges, images and captions visible in the public index.
function attr(tag: string, name: string): string {
  const m = new RegExp("\\s" + name + "\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)')", "i").exec(tag);
  return m ? textValue(m[1] || m[2] || "") : "";
}

function label(section: string, className: string): string {
  const pattern = new RegExp("<(a|span)\\b[^>]*\\bclass=[\"']" + className + "[\"'][^>]*>([\\s\\S]*?)<\\/\\1>", "i");
  const match = pattern.exec(section);
  return match ? textValue(match[2].replace(/<[^>]*>/g, "")) : "";
}

function discoveryCards(html: string, ownerURL = ""): Card[] {
  const cards: Card[] = [];
  const blocks = /(<section\b[^>]*\bclass=["']note-item["'][^>]*>)([\s\S]*?)<\/section>/gi;
  let item;
  while ((item = blocks.exec(html)) && cards.length < 100) {
    const block = item[2];
    const width = Number(attr(item[1], "data-width"));
    const height = Number(attr(item[1], "data-height"));
    const anchor = /<a\b[^>]*\bclass=["']cover(?:\s+[^"']*)?["'][^>]*>/i.exec(block);
    if (!anchor) continue;
    const href = attr(anchor[0], "href");
    let id = "";
    try { id = noteURL(new URL(href, site).toString()); } catch { continue; }
    if (!id && !ownerURL) continue;
    const cover = /<img\b[^>]+>/i.exec(block);
    const title = label(block, "title");
    const author = label(block, "name");
    const byline = /<a\b[^>]*\bclass=["']author["'][^>]*>/i.exec(block);
    const authorURL = byline ? profileURL(attr(byline[0], "href"), site) : "";
    if (ownerURL && authorURL && noteKey(authorURL) !== noteKey(ownerURL)) continue;
    const playable = /\bclass=["']play-icon["']/.test(block);
    cards.push({
      id, author_url: authorURL || ownerURL || undefined, title: title || (author ? author + "的笔记" : "小红书笔记"), remarks: author,
      poster_url: cover ? cdnURL(attr(cover[0], "src")) : "",
      poster_aspect_ratio: width > 0 && height > 0 ? width / height : 0,
      description: "", content_kind: !id ? "preview" : playable ? "video" : "note", playable: !!id && playable,
    });
  }
  return cards;
}

export async function homeFeed() {
  const base = (host.config().baseUrl || site).replace(/\/$/, "");
  const response = await fetch(base + "/zh", { headers: { Accept: "text/html" } });
  if (!response.ok) throw new Error("小红书发现页暂时无法加载");
  const cards = discoveryCards(await response.text());
  if (!cards.length) throw new Error("小红书暂未提供公开的发现内容");
  host.kvSet("feed", JSON.stringify(cards));
  return { sections: [{ id: "discovery", title: "发现", cards }], has_more: false };
}

// Both a server-rendered page and the desktop view's visible profile snapshot
// use the same parser. The snapshot contains public profile and card markup only.
function profilePage(html: string, requested: string, finalURL: string, page: number) {
  const maxBytes = 3 * 1024 * 1024;
  if (!html || html.length > maxBytes || (html.length > maxBytes / 3 &&
      new TextEncoder().encode(html).length > maxBytes)) throw new Error("作者主页内容为空或过大");
  const meta = publicMetadata(html);
  const canonical = profileURL(meta["og:url"] || "");
  const destination = profileURL(finalURL);
  const url = profileURL(requested) || destination || canonical;
  if (!url || (destination && noteKey(destination) !== noteKey(url)) ||
      (meta["og:url"] && (!canonical || noteKey(canonical) !== noteKey(url))) ||
      meta["og:type"]?.toLowerCase() !== "profile") throw new Error("小红书暂未提供这个作者的公开主页资料");
  const name = (meta["og:title"] || "").replace(/\s*[-|]\s*(rednote|小红书)\s*$/i, "").trim();
  if (!name) throw new Error("这个主页缺少公开的作者名称");
  const image = /<img\b[^>]*\bclass=["']user-image["'][^>]*>/i.exec(html);
  const profile = { id: noteKey(url), url, name, bio: meta["og:description"] || "",
    avatar_url: cdnURL(meta["og:image:secure_url"] || "") || (image ? cdnURL(attr(image[0], "src")) : ""),
    following: "", followers: "", likes: "" };
  const stats = /<span\b[^>]*class=["']count["'][^>]*>([^<]*)<\/span>\s*(?:<!--[\s\S]*?-->\s*)*<span\b[^>]*>([^<]*)<\/span>/gi;
  let stat;
  while ((stat = stats.exec(html))) {
    const value = textValue(stat[1]), label = textValue(stat[2]).toLowerCase();
    if (["关注", "follow", "following"].includes(label)) profile.following = value;
    else if (["粉丝", "followers"].includes(label)) profile.followers = value;
    else if (["获赞与收藏", "likes and saves", "likes & saves"].includes(label)) profile.likes = value;
  }
  const cards = page === 1 ? discoveryCards(html, url) : [];
  return { profile, cards, page, has_more: false };
}

async function browseAuthor(input: string, page: number) {
  const url = profileURL(input) || shortProfileURL(input);
  if (!url) throw new Error("请输入小红书作者主页链接");
  const response = await fetch(requestURL(url), { headers: { Accept: "text/html" } });
  if (!response.ok) throw new Error("作者主页暂时无法加载");
  return profilePage(await response.text(), url, response.url || "", page);
}

export async function browseCatalog(q: { query?: string; kind?: string; page?: number; limit?: number; filters?: Record<string,string> }) {
  const query = (q.query || "").trim();
  const page = Math.max(1, q.page || 1);
  const share = /https?:\/\/[^\s<>"'，。；！？「」【】]+/i.exec(query);
  const link = share ? share[0].replace(/[)\]）】》」。，]+$/, "") : "";
  if (q.kind === "author-page") {
    if (!profileURL(link)) throw new Error("请输入小红书作者主页链接");
    return profilePage(q.filters?.html || "", link, link, page);
  }
  if (q.kind === "author" || (link && (profileURL(link) || shortProfileURL(link)))) return browseAuthor(link, page);
  if (share) {
    const id = noteURL(link);
    if (!id) throw new Error("请输入小红书笔记分享链接");
    if (page > 1) return { cards: [], page, has_more: false };
    const caption = query.slice(0, share.index).trim().replace(/\s*复制(本条|这条).*$/, "").slice(0, 180);
    const { card } = await readNote(id, caption);
    saveCard(card);
    return { cards: [card], page, has_more: false };
  }
  if (/^(?:[a-z][\w+.-]*:|\/\/)/i.test(query)) throw new Error("请输入小红书笔记分享链接");
  let cards = library();
  if (query) {
    const seen = new Set(cards.map(c => noteKey(c.id)));
    for (const c of decodeCards(host.kvGet("feed"))) {
      if (!seen.has(noteKey(c.id))) cards.push(c);
    }
    const needle = query.toLowerCase();
    cards = cards.filter(c => [c.title, c.remarks, c.description].join(" ").toLowerCase().includes(needle));
  }
  const limit = Math.max(1, Math.min(100, q.limit || 24));
  const offset = (page - 1) * limit;
  return { cards: cards.slice(offset, offset + limit), page, has_more: cards.length > offset + limit };
}

export async function detail(id: string) {
  const { card } = await readNote(id);
  return { card, description: card.description, current_episode_count: card.playable ? 1 : 0,
    total_episode_count: card.playable ? 1 : 0 };
}

export async function episodes(id: string, offset: number, limit: number) {
  const { card } = await readNote(id);
  const entries = card.playable && !offset ? [{ id, number: 1, title: card.title, token: id }] : [];
  return { episodes: entries, offset, limit, total_count: card.playable ? 1 : 0, has_more: false };
}

export async function resolvePlayable(id: string) {
  const { card, video } = await readNote(id);
  if (!video) throw new Error("这条笔记没有公开的视频地址，请打开原文");
  return { episode_id: id, episode_token: id, display_name: card.title, stream_url: video,
    url_kind: /\.m3u8(?:$|[?#])/i.test(video) ? "m3u8" : "mp4", provider_id: "xiaohongshu" };
}

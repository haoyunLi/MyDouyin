// Two document-start scripts in a fresh WebKit page, never the user's website data.
// A delayed rail replacement reproduces the site's pre-hydration and hydrated layouts.
import AppKit
import WebKit

let scripts = try JSONDecoder().decode([String: String].self, from: Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1])))
let html = """
<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-fixture'">
<style>body{margin:0}.side-bar{position:fixed;width:249px;height:100vh}.with-side-bar{padding-left:268px}.note-item{height:150px}</style>
<div class="main-container"><aside class="side-bar"></aside>
<main class="with-side-bar main-content"><section class="note-item"><button id="post">公开笔记</button></section></main></div>
<script nonce="fixture">
window.hydrateFixture = () => {
 const rail=document.createElement('aside'); rail.className='side-bar';
 rail.innerHTML='<nav class="channel-list">官网菜单</nav>'; document.querySelector('aside').replaceWith(rail);
};
document.querySelector('#post').onclick=()=>{const note=document.createElement('article');note.id='noteContainer';
 note.textContent='官网笔记正文';document.querySelector('main').appendChild(note)};
</script>
"""
let origin = URL(string: "https://www.rednote.com/zh")!
let app = NSApplication.shared
app.setActivationPolicy(.prohibited)
app.finishLaunching()
let config = WKWebViewConfiguration()
config.websiteDataStore = .nonPersistent()

func register(_ key: String) {
    config.userContentController.addUserScript(WKUserScript(source: scripts[key]!, injectionTime: .atDocumentStart, forMainFrameOnly: true))
}
func check(_ condition: Bool, _ message: String) {
    if !condition { print(message); exit(1) }
}
func pump(_ duration: TimeInterval) {
    RunLoop.main.run(until: Date().addingTimeInterval(duration))
}
func js(_ script: String) -> String {
    var output: String?
    view.evaluateJavaScript(script) { value, error in output = error?.localizedDescription ?? String(describing: value ?? "") }
    let deadline = Date().addingTimeInterval(3)
    while output == nil && Date() < deadline { pump(0.01) }
    return output ?? "timeout"
}
func paint() {
    var result: Bool?
    let options = WKSnapshotConfiguration()
    options.afterScreenUpdates = true
    view.takeSnapshot(with: options) { image, _ in result = (image?.size.width ?? 0) > 0 }
    let until = Date().addingTimeInterval(5)
    while result == nil && Date() < until { pump(0.02) }
    check(result == true, "WebKit could not paint isolated document")
}
func loadFixture() {
    let previous = js("String(performance.timeOrigin)")
    view.loadHTMLString(html, baseURL: origin)
    let until = Date().addingTimeInterval(8)
    while Date() < until {
        if js("String(performance.timeOrigin)") != previous &&
            js("String(!!window.__xhsFirstLayout?.readable && !!window.hydrateFixture)") == "true" {
            // Background WebKit may throttle animation callbacks. Snapshot both real
            // layout states explicitly while the parser observer runs across them.
            paint()
            check(js("String(!document.querySelector('.channel-list'))") == "true", "skeleton paint already hydrated")
            check(js("hydrateFixture(); String(!!document.querySelector('.channel-list'))") == "true", "rail never hydrated")
            paint()
            return
        }
        pump(0.04)
    }
    check(false, "fixture did not become readable: " + js("JSON.stringify(window.__xhsFirstLayout)"))
}
register("monitor")
let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 1060, height: 720), configuration: config)
let window = NSWindow(contentRect: view.frame, styleMask: [.borderless], backing: .buffered, defer: false)
window.ignoresMouseEvents = true
window.level = NSWindow.Level(rawValue: -100)
window.contentView = view
window.orderBack(nil)

// Confirm that omitting the fix really exposes the original wide rail.
loadFixture()
check(js("String(__xhsFirstLayout.leaks > 0 && __xhsFirstLayout.first.left === 268)") == "true", "negative control missed original rail")
print("Control", js("JSON.stringify(__xhsFirstLayout)"))
register("preload")
for iteration in 1...2 {
    loadFixture()
    check(js(scripts["chrome"]!) == "ok", "late chrome failed")
    let verdict = js("""
        String(__xhsFirstLayout.first.width === 0 && __xhsFirstLayout.first.left === 0 &&
           !__xhsFirstLayout.first.hydrated && document.querySelector('.channel-list') &&
           __xhsFirstLayout.leaks === 0 &&
           __xhsFirstLayout.readable.width === 0 && __xhsFirstLayout.readable.left === 0)
        """)
    print("Document", iteration, js("JSON.stringify(__xhsFirstLayout)"))
    check(verdict == "true", "rail or indent persisted before hydration")
    check(js(scripts["menu"]!) == "ok" && js("String(document.querySelector('.side-bar').offsetWidth)") == "249", "manual website menu failed")
    check(js(scripts["back"]!) == "ok" && js("String(document.querySelector('.side-bar').offsetWidth)") == "0", "back failed to collapse rail")
    check(js("document.querySelector('#post').click();document.querySelector('#noteContainer').innerText") == "官网笔记正文", "official note did not open")
    view.loadHTMLString("<meta http-equiv='Content-Security-Policy' content=\"default-src 'none'\"><body>blank", baseURL: origin)
    let until = Date().addingTimeInterval(3)
    while js("document.body?.textContent") != "blank" && Date() < until { pump(0.02) }
}
window.orderOut(nil)

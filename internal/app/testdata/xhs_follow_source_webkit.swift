// An in-memory document with an official origin, an ephemeral empty website data
// store and a restrictive CSP. No windows or network requests are needed.
import AppKit
import WebKit

let app = NSApplication.shared
app.setActivationPolicy(.prohibited)
app.finishLaunching()
let config = WKWebViewConfiguration()
config.websiteDataStore = .nonPersistent()
let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 960, height: 720), configuration: config)
final class Runner: NSObject, WKNavigationDelegate {
    var done = false
    var failure = ""
    let script: String
    init(_ script: String) { self.script = script }
    func webView(_ view: WKWebView, didFinish navigation: WKNavigation!) {
        view.evaluateJavaScript(script) { value, error in
            if let error { self.failure = String(describing: error) }
            else if value as? String != "passed" { self.failure = "fixture did not finish" }
            self.done = true
        }
    }
}
let runner = Runner(try String(contentsOfFile: CommandLine.arguments[1], encoding: .utf8))
view.navigationDelegate = runner
view.loadHTMLString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'\"><body></body>", baseURL: URL(string: "https://www.rednote.com/zh")!)
let until = Date().addingTimeInterval(8)
while !runner.done && Date()<until { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
if !runner.done || !runner.failure.isEmpty { print(runner.failure.isEmpty ? "fixture timeout" : runner.failure); exit(1) }

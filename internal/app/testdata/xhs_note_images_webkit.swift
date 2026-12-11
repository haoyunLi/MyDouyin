// Real layout and image decoding in an in-memory document. The CSP admits only
// inline styles and data images. The fixture never opens a window or network URL.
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
    var failure: String?
    let script: String
    init(_ script: String) { self.script = script }
    func webView(_ view: WKWebView, didFinish navigation: WKNavigation!) {
        view.callAsyncJavaScript(script, arguments: [:], in: nil, in: .page) { result in
            switch result {
            case .failure(let error): self.failure = String(describing: error)
            case .success(let value): if value as? String != "passed" { self.failure = "fixture did not finish" }
            }
            self.done = true
        }
    }
}
let runner = Runner(try String(contentsOfFile: CommandLine.arguments[1], encoding: .utf8))
view.navigationDelegate = runner
view.loadHTMLString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; img-src data:; style-src 'unsafe-inline'\"><body></body>", baseURL: URL(string: "https://www.rednote.com/zh")!)
let until = Date().addingTimeInterval(10)
while !runner.done && Date()<until { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
if let error = runner.failure { print(error); exit(1) }
if !runner.done { print("fixture timeout"); exit(1) }

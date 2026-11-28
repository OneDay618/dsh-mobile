import UIKit
import WebKit

@UIApplicationMain
class AppDelegate: UIResponder, UIApplicationDelegate {
    var window: UIWindow?
    var web: WKWebView?

    func application(_ application: UIApplication,
                     didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {

        let w = UIWindow(frame: UIScreen.main.bounds)
        let vc = UIViewController()
        vc.view.backgroundColor = .black
        w.rootViewController = vc
        w.makeKeyAndVisible()
        window = w

        // 启动内嵌的 Go 内核（libdsh.a，导出 StartDSH）
        _ = StartDSH(8765)

        let cfg = WKWebViewConfiguration()
        cfg.allowsInlineMediaPlayback = true
        cfg.mediaTypesRequiringUserActionForPlayback = []

        let wv = WKWebView(frame: UIScreen.main.bounds, configuration: cfg)
        wv.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        wv.backgroundColor = .black
        wv.isOpaque = false
        vc.view.addSubview(wv)
        self.web = wv

        waitForServer(tries: 0)
        return true
    }

    func waitForServer(tries: Int) {
        guard tries < 120 else { return }
        var req = URLRequest(url: URL(string: "http://127.0.0.1:8765/ping")!)
        req.timeoutInterval = 2
        URLSession.shared.dataTask(with: req) { data, _, _ in
            if let d = data, let s = String(data: d, encoding: .utf8), s.contains("ok") {
                DispatchQueue.main.async { self.loadUI() }
            } else {
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.25) {
                    self.waitForServer(tries: tries + 1)
                }
            }
        }.resume()
    }

    func loadUI() {
        guard let wv = web else { return }
        var req = URLRequest(url: URL(string: "http://127.0.0.1:8765/")!)
        req.cachePolicy = .reloadIgnoringLocalCacheData
        req.timeoutInterval = 15
        wv.load(req)
    }
}

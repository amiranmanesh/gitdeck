import AppKit
import WebKit

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, WKNavigationDelegate, WKScriptMessageHandler, NSWindowDelegate {
    private let daemon = Daemon()
    private var window: NSWindow!
    private var webView: WKWebView!
    private var statusItem: NSStatusItem!
    private var loadedUI = false
    private let bg = NSColor(srgbRed: 0x0e / 255, green: 0x16 / 255, blue: 0x21 / 255, alpha: 1)

    // MARK: lifecycle

    func applicationDidFinishLaunching(_ note: Notification) {
        buildMenus()
        buildStatusItem()
        buildWindow()
        NSApp.activate(ignoringOtherApps: true)
        log("window shown", since: launchedAt)
        bootstrap()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        showWindow()
        return true
    }

    func applicationWillTerminate(_ note: Notification) {
        daemon.stopChild()
    }

    // MARK: window + web view

    private func buildWindow() {
        let cfg = WKWebViewConfiguration()
        cfg.userContentController.add(self, name: "gitdeck")
        cfg.websiteDataStore = .default()
        webView = WKWebView(frame: .zero, configuration: cfg)
        webView.navigationDelegate = self
        webView.underPageBackgroundColor = bg
        webView.allowsBackForwardNavigationGestures = false
        if #available(macOS 13.3, *) { webView.isInspectable = true }  // Safari > Develop can attach; localhost only

        window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1280, height: 800),
            styleMask: [.titled, .closable, .miniaturizable, .resizable],
            backing: .buffered, defer: false)
        window.title = "GitDeck"
        window.minSize = NSSize(width: 360, height: 480)
        window.backgroundColor = bg
        window.isReleasedWhenClosed = false
        window.delegate = self
        window.contentView = webView
        if !window.setFrameUsingName("GitDeckMain") { window.center() }
        window.setFrameAutosaveName("GitDeckMain")
        window.makeKeyAndOrderFront(nil)
        webView.loadHTMLString(page(title: "Starting GitDeck…", body: ""), baseURL: nil)
    }

    func showWindow() {
        if window.isMiniaturized { window.deminiaturize(nil) }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        if !loadedUI { bootstrap() }
    }

    /// Makes sure a daemon answers, then loads the web UI. Runs off the main thread so the window appears at once.
    private func bootstrap() {
        let t = CFAbsoluteTimeGetCurrent()
        let d = daemon
        Task.detached {
            let err = d.ensureRunning()
            await MainActor.run {
                if let err = err {
                    self.loadedUI = false
                    self.webView.loadHTMLString(self.page(title: "GitDeck can't reach its daemon", body: "\(err.description)<p class=\"hint\">Press ⌘R to try again.</p>"), baseURL: nil)
                } else {
                    self.log("daemon ready", since: t)
                    self.loadedUI = true
                    self.webView.load(URLRequest(url: d.baseURL))
                }
            }
        }
    }

    private func page(title: String, body: String) -> String {
        """
        <!doctype html><meta charset="utf-8"><meta name="color-scheme" content="dark light">
        <style>body{margin:0;height:100vh;display:grid;place-items:center;background:#0e1621;color:#d6e0ec;font:15px -apple-system,system-ui,sans-serif}
        main{max-width:30rem;padding:2rem}h1{font-size:1.1rem;font-weight:600;margin:0 0 .6rem}p{color:#8195ac;line-height:1.5;margin:.4rem 0}.hint{color:#f5b83d}</style>
        <main><h1>\(title)</h1><p>\(body)</p></main>
        """
    }

    // MARK: WKNavigationDelegate

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url else { return decisionHandler(.cancel) }
        let local = url.scheme == "about" || url.scheme == "data" || (url.host == "127.0.0.1" && url.port == daemon.port)
        if local { return decisionHandler(.allow) }
        if url.scheme == "http" || url.scheme == "https" { NSWorkspace.shared.open(url) }
        decisionHandler(.cancel)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        if loadedUI, webView.url?.host == "127.0.0.1" { log("ui loaded", since: launchedAt) }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        loadedUI = false
        webView.loadHTMLString(page(title: "GitDeck can't reach its daemon", body: "\(error.localizedDescription)<p class=\"hint\">Press ⌘R to try again.</p>"), baseURL: nil)
    }

    // MARK: JS bridge (window.webkit.messageHandlers.gitdeck)

    func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
        guard let body = message.body as? [String: Any], let type = body["type"] as? String else { return }
        if type == "pickFolder" {
            pickFolder { path in
                let arg: String
                if let p = path, let d = try? JSONSerialization.data(withJSONObject: [p]), let s = String(data: d, encoding: .utf8) {
                    arg = "\(s)[0]"
                } else {
                    arg = "null"
                }
                self.webView.evaluateJavaScript("window.__gitdeck && window.__gitdeck.folderPicked(\(arg))", completionHandler: nil)
            }
        }
    }

    private func pickFolder(_ done: @escaping (String?) -> Void) {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = false
        panel.prompt = "Add folder"
        panel.message = "Choose a folder. GitDeck finds every git repository inside it."
        panel.beginSheetModal(for: window) { resp in
            done(resp == .OK ? panel.url?.path : nil)
        }
    }

    // MARK: menus

    private func buildMenus() {
        let main = NSMenu()
        func add(_ menu: NSMenu, _ title: String, _ sel: Selector?, _ key: String = "", _ mods: NSEvent.ModifierFlags = .command, target: AnyObject? = nil) {
            let it = NSMenuItem(title: title, action: sel, keyEquivalent: key)
            it.keyEquivalentModifierMask = mods
            it.target = target
            menu.addItem(it)
        }
        func submenu(_ title: String) -> NSMenu {
            let item = NSMenuItem(); main.addItem(item)
            let m = NSMenu(title: title); item.submenu = m
            return m
        }

        let appMenu = submenu("GitDeck")
        add(appMenu, "About GitDeck", #selector(NSApplication.orderFrontStandardAboutPanel(_:)))
        add(appMenu, "Settings…", #selector(settingsMenu), ",", target: self)
        appMenu.addItem(.separator())
        add(appMenu, "Add Folder…", #selector(addFolderMenu), "o", target: self)
        add(appMenu, "Open in Browser", #selector(openInBrowser), "b", [.command, .shift], target: self)
        appMenu.addItem(.separator())
        add(appMenu, "Hide GitDeck", #selector(NSApplication.hide(_:)), "h")
        add(appMenu, "Hide Others", #selector(NSApplication.hideOtherApplications(_:)), "h", [.command, .option])
        appMenu.addItem(.separator())
        add(appMenu, "Quit GitDeck", #selector(NSApplication.terminate(_:)), "q")

        let edit = submenu("Edit")
        add(edit, "Undo", Selector(("undo:")), "z")
        add(edit, "Redo", Selector(("redo:")), "z", [.command, .shift])
        edit.addItem(.separator())
        add(edit, "Cut", #selector(NSText.cut(_:)), "x")
        add(edit, "Copy", #selector(NSText.copy(_:)), "c")
        add(edit, "Paste", #selector(NSText.paste(_:)), "v")
        add(edit, "Select All", #selector(NSText.selectAll(_:)), "a")

        let view = submenu("View")
        add(view, "Reload", #selector(reload), "r", target: self)
        add(view, "Actual Size", #selector(zoomReset), "0", target: self)
        add(view, "Zoom In", #selector(zoomIn), "+", target: self)
        add(view, "Zoom Out", #selector(zoomOut), "-", target: self)
        view.addItem(.separator())
        add(view, "Enter Full Screen", #selector(NSWindow.toggleFullScreen(_:)), "f", [.command, .control])

        let win = submenu("Window")
        add(win, "Minimize", #selector(NSWindow.performMiniaturize(_:)), "m")
        add(win, "Close", #selector(NSWindow.performClose(_:)), "w")
        NSApp.windowsMenu = win

        NSApp.mainMenu = main
    }

    private func buildStatusItem() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        if let b = statusItem.button {
            // The GitDeck mark (template, so macOS tints it for light/dark menu bars); the SF Symbol is only a fallback.
            var img: NSImage? = nil
            if let url = Bundle.main.url(forResource: "MenuBarIcon@2x", withExtension: "png"), let i = NSImage(contentsOf: url) {
                i.size = NSSize(width: 18, height: 18)
                i.accessibilityDescription = "GitDeck"
                img = i
            } else {
                img = NSImage(systemSymbolName: "arrow.triangle.branch", accessibilityDescription: "GitDeck")
            }
            img?.isTemplate = true
            b.image = img
            b.toolTip = "GitDeck"
        }
        let m = NSMenu()
        let open = NSMenuItem(title: "Open GitDeck", action: #selector(showFromMenu), keyEquivalent: ""); open.target = self
        let browser = NSMenuItem(title: "Open in Browser", action: #selector(openInBrowser), keyEquivalent: ""); browser.target = self
        let add = NSMenuItem(title: "Add Folder…", action: #selector(addFolderMenu), keyEquivalent: ""); add.target = self
        let quit = NSMenuItem(title: "Quit GitDeck", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "")
        m.addItem(open); m.addItem(browser); m.addItem(add); m.addItem(.separator()); m.addItem(quit)
        statusItem.menu = m
    }

    @objc private func showFromMenu() { showWindow() }
    @objc private func openInBrowser() { NSWorkspace.shared.open(daemon.baseURL) }
    @objc private func addFolderMenu() {
        showWindow()
        webView.evaluateJavaScript("window.__gitdeck && window.__gitdeck.addFolder && window.__gitdeck.addFolder()", completionHandler: nil)
    }
    @objc private func settingsMenu() {
        showWindow()
        webView.evaluateJavaScript("window.__gitdeck && window.__gitdeck.openSettings && window.__gitdeck.openSettings()", completionHandler: nil)
    }
    @objc private func reload() { bootstrap() }
    @objc private func zoomIn() { webView.pageZoom = min(3, webView.pageZoom + 0.1) }
    @objc private func zoomOut() { webView.pageZoom = max(0.5, webView.pageZoom - 0.1) }
    @objc private func zoomReset() { webView.pageZoom = 1 }

    // MARK: timing log

    private func log(_ what: String, since t: CFAbsoluteTime) {
        let ms = Int((CFAbsoluteTimeGetCurrent() - t) * 1000)
        let line = "gitdeck-app: \(what) +\(ms) ms\n"
        FileHandle.standardError.write(Data(line.utf8))
        if let p = ProcessInfo.processInfo.environment["GITDECK_APP_LOG"], let h = FileHandle(forWritingAtPath: p) ?? {
            FileManager.default.createFile(atPath: p, contents: nil); return FileHandle(forWritingAtPath: p) }() {
            h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close()
        }
    }
}

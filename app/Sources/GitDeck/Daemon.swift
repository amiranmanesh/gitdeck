import Foundation

/// Finds, starts and talks to the gitdeckd daemon. The app is only a shell: all git work happens in the daemon.
final class Daemon {
    let port: Int
    var baseURL: URL { URL(string: "http://127.0.0.1:\(port)")! }
    private var child: Process?

    init() {
        port = Daemon.configuredPort()
    }

    static func homeDir() -> URL {
        if let h = ProcessInfo.processInfo.environment["GITDECK_HOME"], !h.isEmpty { return URL(fileURLWithPath: h) }
        return FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support/gitdeck")
    }

    static func configuredPort() -> Int {
        if let p = ProcessInfo.processInfo.environment["GITDECK_PORT"], let n = Int(p), n > 0 { return n }
        let cfg = homeDir().appendingPathComponent("config.json")
        if let data = try? Data(contentsOf: cfg),
           let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let n = obj["port"] as? Int, n > 0 { return n }
        return 47823
    }

    /// True when something answers /api/health on our port (a launchd daemon, `make up`, or a previous run).
    func isUp(timeout: TimeInterval = 0.25) -> Bool {
        var req = URLRequest(url: baseURL.appendingPathComponent("api/health"))
        req.timeoutInterval = timeout
        req.cachePolicy = .reloadIgnoringLocalCacheData
        let sem = DispatchSemaphore(value: 0)
        var ok = false
        URLSession.shared.dataTask(with: req) { data, resp, _ in
            if let http = resp as? HTTPURLResponse, http.statusCode == 200, let d = data,
               let s = String(data: d, encoding: .utf8), s.contains("\"ok\"") { ok = true }
            sem.signal()
        }.resume()
        _ = sem.wait(timeout: .now() + timeout + 0.2)
        return ok
    }

    func daemonBinary() -> URL? {
        let fm = FileManager.default
        var candidates: [URL] = []
        if let e = ProcessInfo.processInfo.environment["GITDECK_DAEMON"], !e.isEmpty { candidates.append(URL(fileURLWithPath: e)) }
        if let r = Bundle.main.resourceURL { candidates.append(r.appendingPathComponent("gitdeckd")) }
        if let x = Bundle.main.executableURL { candidates.append(x.deletingLastPathComponent().appendingPathComponent("gitdeckd")) }
        candidates.append(Daemon.homeDir().appendingPathComponent("bin/gitdeckd"))
        candidates.append(URL(fileURLWithPath: "/usr/local/bin/gitdeckd"))
        candidates.append(URL(fileURLWithPath: "/opt/homebrew/bin/gitdeckd"))
        return candidates.first { fm.isExecutableFile(atPath: $0.path) }
    }

    enum StartError: Error, CustomStringConvertible {
        case notFound
        case failed(String)
        var description: String {
            switch self {
            case .notFound: return "gitdeckd was not found next to the app. Run `make build` again, or install the background service with `make install`."
            case .failed(let m): return m
            }
        }
    }

    /// Starts a private daemon when none is running. The app stops it again when it quits.
    func ensureRunning() -> StartError? {
        if isUp() { return nil }
        guard let bin = daemonBinary() else { return .notFound }
        let p = Process()
        p.executableURL = bin
        p.arguments = ["serve", "--port", String(port)]
        p.standardInput = FileHandle.nullDevice
        let logURL = Daemon.homeDir().appendingPathComponent("app-daemon.log")
        try? FileManager.default.createDirectory(at: Daemon.homeDir(), withIntermediateDirectories: true)
        FileManager.default.createFile(atPath: logURL.path, contents: nil)
        if let h = try? FileHandle(forWritingTo: logURL) {
            p.standardOutput = h
            p.standardError = h
        }
        do { try p.run() } catch { return .failed("Could not start gitdeckd: \(error.localizedDescription)") }
        child = p
        let deadline = Date().addingTimeInterval(6)
        while Date() < deadline {
            if isUp(timeout: 0.15) { return nil }
            if !p.isRunning {
                return .failed("gitdeckd stopped right after it started. Port \(port) may be taken by another program; see \(logURL.path).")
            }
            Thread.sleep(forTimeInterval: 0.03)
        }
        return .failed("gitdeckd did not answer on port \(port) within 6 seconds. See \(logURL.path).")
    }

    func stopChild() {
        if let p = child, p.isRunning { p.terminate() }
        child = nil
    }
}

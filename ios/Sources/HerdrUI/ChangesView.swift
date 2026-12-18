import BridgeKit
import SwiftUI
#if canImport(WebKit) && canImport(UIKit)
import WebKit
#endif

/// What the agent changed in its repo: git status plus per-file diffs, with a review checklist.
struct ChangesView: View {
    @Environment(AppModel.self) private var model
    let agent: Agent

    @State private var changes: Changes?
    @State private var diffs: [String: FileDiff] = [:]
    @State private var problem: String?
    @State private var viewed: Set<String> = []

    private var canWrite: Bool { model.client?.canWrite == true }

    var body: some View {
        List {
            if let problem { Section { Label(problem, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) } }
            if let c = changes {
                if !c.files.isEmpty { checklist(c.files) }
                Section {
                    ForEach(c.files, id: \.path) { f in
                        HStack(spacing: 4) {
                            checkButton(f.path)
                            NavigationLink {
                                if let d = diffs[f.path] { FileDiffView(agent: agent, diff: d) } else { FileViewerView(agent: agent, path: f.path) }
                            } label: { row(f) }
                        }
                    }
                } header: { Text("\(c.root) · \(c.branch) · \(c.files.count) changed") }
                footer: { if c.truncated { Text("The diff is large; the end is cut off. Open files to see them in full.") } }
            }
        }
        .overlay {
            if let c = changes, c.files.isEmpty { ContentUnavailableView("No changes", systemImage: "checkmark.circle", description: Text("The working tree matches the last commit.")) }
            else if changes == nil && problem == nil { ProgressView() }
        }
        .navigationTitle("Changes")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                NavigationLink { TurnsView(agent: agent) } label: { Label("Turns", systemImage: "clock.arrow.circlepath") }
            }
        }
        .refreshable { await load() }
        .task { await load() }
    }

    private func checklist(_ files: [ChangedFile]) -> some View {
        let done = files.filter { viewed.contains($0.path) }.count
        let all = done == files.count
        return Section {
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Text("\(done) of \(files.count) reviewed").font(.subheadline.weight(.medium)).monospacedDigit()
                    Spacer()
                    Button(all ? "Clear all" : "Mark all reviewed", systemImage: all ? "circle" : "checkmark.circle") {
                        setViewed(files.map(\.path), !all)
                    }
                    .font(.subheadline).frame(minHeight: 44)
                    .disabled(!canWrite)
                }
                ProgressView(value: Double(done), total: Double(files.count)).accessibilityHidden(true)
            }
        } footer: { if !canWrite { Text("Read-only. Pair the write key in Settings to keep a checklist.") } }
    }

    private func checkButton(_ path: String) -> some View {
        let on = viewed.contains(path)
        return Button { setViewed([path], !on) } label: {
            Image(systemName: on ? "checkmark.circle.fill" : "circle").font(.title3)
                .foregroundStyle(on ? Theme.tint : .secondary)
                .frame(minWidth: 44, minHeight: 44)
        }
        .buttonStyle(.borderless)
        .disabled(!canWrite)
        .accessibilityLabel(on ? "Reviewed, \((path as NSString).lastPathComponent)" : "Not reviewed, \((path as NSString).lastPathComponent)")
        .accessibilityHint("Double tap to mark \(on ? "not reviewed" : "reviewed")")
    }

    /// Updates the checkmarks at once and puts them back if the bridge refuses.
    private func setViewed(_ paths: [String], _ on: Bool) {
        guard let client = model.client else { return }
        let before = viewed
        if on { viewed.formUnion(paths) } else { viewed.subtract(paths) }
        Task {
            do {
                for i in stride(from: 0, to: paths.count, by: 200) {
                    try await client.setViewed(Array(paths[i..<min(i + 200, paths.count)]), viewed: on, pane: agent.paneId)
                }
                problem = nil
            } catch {
                viewed = before
                problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription
            }
        }
    }

    private func row(_ f: ChangedFile) -> some View {
        let d = diffs[f.path]
        return HStack(spacing: 10) {
            Image(systemName: symbol(f)).foregroundStyle(tint(f)).frame(width: 22).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text((f.path as NSString).lastPathComponent).lineLimit(1)
                Text(f.path).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.head)
            }
            Spacer()
            if f.untracked { Text("New").font(.caption).foregroundStyle(.secondary) }
            else if let d {
                Text("+\(d.additions)").foregroundStyle(.green)
                Text("−\(d.deletions)").foregroundStyle(.red)
            }
        }
        .font(.subheadline.monospacedDigit())
        .accessibilityElement(children: .combine)
    }

    private func symbol(_ f: ChangedFile) -> String {
        if f.untracked { return "plus.circle.fill" }
        return f.status.contains("D") ? "minus.circle.fill" : "pencil.circle.fill"
    }

    private func tint(_ f: ChangedFile) -> Color {
        if f.untracked { return .green }
        return f.status.contains("D") ? .red : .orange
    }

    private func load() async {
        guard let client = model.client else { return }
        do {
            let c = try await client.changes(agent.paneId)
            changes = c; problem = nil
            viewed = Set(c.files.filter(\.viewed).map(\.path))
            diffs = Dictionary(parseDiff(c.diff).map { ($0.path, $0) }, uniquingKeysWith: { a, _ in a })
        } catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }
}

struct FileDiffView: View {
    private struct Target: Identifiable {
        let id: Int
        let ref: DiffLineRef
        let line: DiffLine
    }

    let agent: Agent
    let diff: FileDiff
    /// Past turns: the file may have moved on, so no line comments and no live file.
    var readOnly = false

    @State private var commenting: Target?

    var body: some View {
        let refs = diffLineRefs(diff.lines)
        ScrollView([.vertical, .horizontal]) {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(Array(diff.lines.enumerated()), id: \.offset) { i, l in
                    if let ref = refs[i], !readOnly {
                        Button { commenting = Target(id: i, ref: ref, line: l) } label: { row(l) }
                            .buttonStyle(.plain)
                            .accessibilityHint("Comment on line \(ref.number)")
                    } else { row(l) }
                }
            }
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .sheet(item: $commenting) { t in LineCommentSheet(agent: agent, path: diff.path, ref: t.ref, line: t.line) }
        .background(Theme.card)
        .navigationTitle((diff.path as NSString).lastPathComponent)
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .toolbar {
            if !readOnly {
                ToolbarItem(placement: .primaryAction) {
                    NavigationLink { FileViewerView(agent: agent, path: diff.path) } label: { Label("Open file", systemImage: "doc.text") }
                }
            }
        }
    }

    private func row(_ l: DiffLine) -> some View {
        Text(l.text.isEmpty ? " " : l.text)
            .font(.system(.footnote, design: .monospaced))
            .foregroundStyle(l.kind == .meta ? .secondary : .primary)
            .padding(.horizontal, 10).padding(.vertical, 1)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(tint(l.kind))
            .fixedSize(horizontal: true, vertical: false)
    }

    private func tint(_ k: DiffLine.Kind) -> Color {
        switch k {
        case .add: .green.opacity(0.18)
        case .del: .red.opacity(0.18)
        case .hunk: .indigo.opacity(0.14)
        default: .clear
        }
    }
}

/// Sends a note about one diff line to the agent as a prompt.
struct LineCommentSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let agent: Agent
    let path: String
    let ref: DiffLineRef
    let line: DiffLine

    @State private var comment = ""
    @State private var sending = false
    @State private var problem: String?

    private var text: String? { reviewCommentPrompt(path: path, ref: ref, line: line, comment: comment) }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text(line.text).font(.system(.footnote, design: .monospaced)).textSelection(.enabled)
                } header: { Text("\(path) · line \(ref.number) (\(ref.isNew ? "new" : "old"))").textCase(nil) }
                Section("Comment") {
                    TextField("What should the agent change?", text: $comment, axis: .vertical).lineLimit(3...8)
                        .onChange(of: comment) { if comment.count > 1000 { comment = String(comment.prefix(1000)) } }
                }
                if model.client?.canWrite != true {
                    Label("Read-only. Pair the write key in Settings to message agents.", systemImage: "lock").font(.footnote).foregroundStyle(.secondary)
                }
                if let problem { Label(problem, systemImage: "exclamationmark.triangle.fill").font(.footnote).foregroundStyle(.red) }
                Button { Task { await send() } } label: {
                    if sending { ProgressView().frame(maxWidth: .infinity) } else { Label("Send to agent", systemImage: "paperplane.fill").frame(maxWidth: .infinity) }
                }
                .buttonStyle(.borderedProminent)
                .disabled(sending || text == nil || model.client?.canWrite != true)
            }
            .navigationTitle("Comment")
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
    }

    private func send() async {
        guard let client = model.client, let text else { return }
        sending = true; problem = nil
        defer { sending = false }
        do {
            let rev = try await client.screen(agent.paneId).revision
            try await client.prompt(text, pane: agent.paneId, revision: rev)
            dismiss()
        } catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }
}

/// Renders a file the agent produced: text, markdown, images, and HTML with scripts and network off.
struct FileViewerView: View {
    @Environment(AppModel.self) private var model
    let agent: Agent
    let path: String

    @State private var file: FileContent?
    @State private var problem: String?
    @State private var source = false

    private var ext: String { (path as NSString).pathExtension.lowercased() }
    private var renderable: Bool { ["md", "markdown", "html", "htm"].contains(ext) }

    var body: some View {
        Group {
            if let f = file { content(f) }
            else if let problem { ContentUnavailableView(problem, systemImage: "exclamationmark.triangle") }
            else { ProgressView() }
        }
        .background(Theme.ground)
        .navigationTitle((path as NSString).lastPathComponent)
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .toolbar {
            if renderable, file?.kind == "text" {
                ToolbarItem(placement: .primaryAction) {
                    Button(source ? "Preview" : "Source", systemImage: source ? "eye" : "chevron.left.forwardslash.chevron.right") { source.toggle() }
                }
            }
        }
        .task(id: path) {
            guard let client = model.client else { return }
            do { file = try await client.file(path, pane: agent.paneId) }
            catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
        }
    }

    @ViewBuilder private func content(_ f: FileContent) -> some View {
        switch f.kind {
        case "image":
            #if canImport(UIKit)
            if let d = f.base64.flatMap({ Data(base64Encoded: $0) }), let img = UIImage(data: d) {
                ScrollView([.vertical, .horizontal]) { Image(uiImage: img).resizable().scaledToFit().padding() }
            } else { ContentUnavailableView("Can't decode this image", systemImage: "photo") }
            #else
            ContentUnavailableView("Image preview needs iOS", systemImage: "photo")
            #endif
        case "text":
            let text = f.text ?? ""
            if !source, ["md", "markdown"].contains(ext) {
                ScrollView { markdown(text).frame(maxWidth: .infinity, alignment: .leading).padding(16) }
            } else if !source, ["html", "htm"].contains(ext) {
                #if canImport(UIKit) && canImport(WebKit)
                SafeHTML(html: text)
                #else
                plain(text)
                #endif
            } else { plain(text) }
        default:
            ContentUnavailableView("No preview for this file type", systemImage: "doc", description: Text("\(f.size) bytes"))
        }
    }

    private func plain(_ t: String) -> some View {
        ScrollView([.vertical, .horizontal]) {
            Text(t).font(.system(.footnote, design: .monospaced)).textSelection(.enabled)
                .fixedSize(horizontal: true, vertical: false).padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    // ponytail: inline markdown only (bold, italic, code, links); headings and lists show as plain lines.
    private func markdown(_ t: String) -> Text {
        let a = try? AttributedString(markdown: t, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))
        return Text(a ?? AttributedString(t))
    }
}

#if canImport(WebKit) && canImport(UIKit)
/// JavaScript off, every request blocked by CSP, links never followed.
struct SafeHTML: UIViewRepresentable {
    let html: String

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> WKWebView {
        let cfg = WKWebViewConfiguration()
        cfg.defaultWebpagePreferences.allowsContentJavaScript = false
        cfg.websiteDataStore = .nonPersistent()
        let v = WKWebView(frame: .zero, configuration: cfg)
        v.navigationDelegate = context.coordinator
        return v
    }

    func updateUIView(_ v: WKWebView, context: Context) {
        let csp = #"<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:"><meta name="viewport" content="width=device-width, initial-scale=1">"#
        v.loadHTMLString(csp + html, baseURL: nil)
    }

    final class Coordinator: NSObject, WKNavigationDelegate {
        func webView(_ w: WKWebView, decidePolicyFor a: WKNavigationAction) async -> WKNavigationActionPolicy {
            a.navigationType == .other ? .allow : .cancel
        }
    }
}
#endif

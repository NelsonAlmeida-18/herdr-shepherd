import BridgeKit
import SwiftUI

/// Starts an agent from a template the Mac's owner set up: a new git worktree plus the first prompt.
struct NewAgentSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let templates: [DispatchTemplate]

    @State private var chosen: String
    @State private var prompt = ""
    @State private var starting = false
    @State private var problem: String?
    @State private var dictation = Dictation()

    init(templates: [DispatchTemplate]) {
        self.templates = templates
        _chosen = State(initialValue: templates.first?.name ?? "")
    }

    private var canStart: Bool {
        model.client?.canWrite == true && !starting && !prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Template") {
                    Picker("Template", selection: $chosen) {
                        ForEach(templates) { Text("\($0.name) · \($0.agent) · \(($0.repo as NSString).lastPathComponent)").tag($0.name) }
                    }
                    .pickerStyle(.inline).labelsHidden()
                }
                Section {
                    HStack(alignment: .top) {
                        TextField("What should the agent do?", text: $prompt, axis: .vertical).lineLimit(3...8)
                        if dictation.available {
                            Button { dictation.toggle(base: prompt) { prompt = $0 } } label: {
                                Label(dictation.listening ? "Stop dictating" : "Dictate", systemImage: dictation.listening ? "mic.fill" : "mic")
                                    .labelStyle(.iconOnly).font(.title3).frame(minWidth: 44, minHeight: 44)
                                    .foregroundStyle(dictation.listening ? Color.red : Color.accentColor)
                            }
                            .buttonStyle(.borderless)
                        }
                    }
                } header: { Text("First prompt") } footer: { Text("Creates a new git branch and worktree on your computer.") }
                if model.client?.canWrite != true {
                    Label("Read-only. Pair the write key in Settings to start agents.", systemImage: "lock").font(.footnote).foregroundStyle(.secondary)
                }
                if let problem { Label(problem, systemImage: "exclamationmark.triangle.fill").font(.footnote).foregroundStyle(.red) }
                Button { Task { await start() } } label: {
                    if starting {
                        HStack { ProgressView(); Text("Starting… this can take up to 40 seconds") }.frame(maxWidth: .infinity)
                    } else { Label("Start", systemImage: "play.fill").frame(maxWidth: .infinity) }
                }
                .buttonStyle(.borderedProminent)
                .frame(minHeight: 44)
                .disabled(!canStart)
            }
            .navigationTitle("New agent")
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(starting) } }
            .interactiveDismissDisabled(starting)
            .onDisappear { dictation.stop() }
            .onChange(of: dictation.error) { _, e in if let e { problem = e } }
        }
    }

    private func start() async {
        guard let client = model.client else { return }
        dictation.stop()
        starting = true; problem = nil
        defer { starting = false }
        do {
            let r = try await client.dispatch(template: chosen, prompt: prompt)
            await model.refresh()
            model.openPane = r.pane
            dismiss()
        } catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }
}

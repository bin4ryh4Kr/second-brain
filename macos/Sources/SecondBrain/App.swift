import SwiftUI
import AppKit

@main
struct SecondBrainApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate
    @State private var state = AppState()

    var body: some Scene {
        WindowGroup("Second Brain", id: "main") {
            ContentView()
                .environment(state)
                .frame(minWidth: 1040, minHeight: 680)
                .task {
                    delegate.state = state
                    if Snapshot.runIfRequested() { return }
                    await state.start()
                }
        }
        .commands {
            CommandGroup(after: .newItem) {
                Button("Quick Capture…") { NotificationCenter.default.post(name: .quickCapture, object: nil) }
                    .keyboardShortcut("k", modifiers: [.command, .shift])
            }
            CommandMenu("Brain") {
                Button("Command Palette…") { NotificationCenter.default.post(name: .commandPalette, object: nil) }
                    .keyboardShortcut("k")
                Button("Refresh") { Task { await state.refresh() } }.keyboardShortcut("r")
                Divider()
                ForEach(Array(NavSection.allCases.enumerated()), id: \.element) { i, s in
                    Button(s.rawValue) { state.section = s }.keyboardShortcut(KeyEquivalent(Character("\(i + 1)")))
                }
            }
        }

        MenuBarExtra("Second Brain", systemImage: "brain.head.profile") {
            MenuBarCapture().environment(state)
        }
        .menuBarExtraStyle(.window)

        Settings {
            SettingsView().environment(state).frame(width: 540).preferredColorScheme(.dark)
        }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    var state: AppState?
    func applicationWillTerminate(_ notification: Notification) {
        MainActor.assumeIsolated { state?.server.stop() }
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

extension Notification.Name {
    static let quickCapture = Notification.Name("quickCapture")
    static let commandPalette = Notification.Name("commandPalette")
}

import MaktabaKit
import SwiftUI

/// The home at a glance: its name and release, whether the queue runs, what waits and
/// what failed, its machines, its updates and processes (each a page of its own).
struct HomeStatusView: View {
    let user: User
    @Environment(RemoteModel.self) private var model
    @Environment(\.reportProblem) private var reportProblem

    var body: some View {
        List {
            ProblemSection()
            Section("Home") {
                LabeledContent("Name", value: model.session.current?.name ?? model.cluster?.home.name ?? "")
                if let url = model.session.current?.url {
                    LabeledContent("Address", value: url.absoluteString)
                }
                if let v = model.cluster?.home.version, !v.isEmpty {
                    LabeledContent("Release", value: v)
                }
                LabeledContent("Signed in as", value: user.username)
                // the parts switched off on the home, with the way to the Components page (51.11)
                let off = model.session.capabilities.current.offComponents.count
                if off > 0, let home = model.session.client?.home {
                    Link(destination: Capabilities.componentsPage(home)) {
                        Label {
                            Text(verbatim: FeatureWords.partsOff(off))
                        } icon: {
                            Image(systemName: "poweroff")
                        }
                        .foregroundStyle(Color.brass)
                    }
                    .accessibilityIdentifier("home.partsOff")
                }
            }
            Section("Running work") {
                NavigationLink {
                    UpdatesView()
                } label: {
                    LabeledContent {
                        Text(updatesSummary).lineLimit(2)
                    } label: {
                        Label("Updates", systemImage: "arrow.down.circle")
                    }
                }
                .accessibilityIdentifier("home.updates")
                NavigationLink {
                    ProcessesView()
                } label: {
                    LabeledContent {
                        Text(processesSummary).lineLimit(2)
                    } label: {
                        Label("Processes", systemImage: "cpu")
                    }
                }
                .accessibilityIdentifier("home.processes")
                if let held = model.updates?.tvHeld, held.tv.held {
                    Label(held.summary, systemImage: "tv").foregroundStyle(Color.brass)
                }
            }
            // Epic 53: what went wrong on the home, its lines, its charts, people's reports, recovery
            Section("Diagnostics") {
                NavigationLink {
                    ErrorsView()
                } label: {
                    Label("Errors", systemImage: "exclamationmark.octagon")
                        .badge(model.newErrors ?? 0)
                }
                .accessibilityIdentifier("home.errors")
                NavigationLink {
                    LogsView()
                } label: {
                    Label("Logs", systemImage: "text.magnifyingglass")
                }
                .accessibilityIdentifier("home.logs")
                NavigationLink {
                    DashboardsView()
                } label: {
                    Label("Dashboards", systemImage: "chart.xyaxis.line")
                }
                .accessibilityIdentifier("home.dashboards")
                NavigationLink {
                    ReportsInboxView()
                } label: {
                    Label("Problem reports", systemImage: "tray")
                }
                .accessibilityIdentifier("home.reports")
                // the supervisor's console, which answers with the API or the database down (53.04)
                NavigationLink {
                    RecoveryView()
                } label: {
                    Label("Recovery", systemImage: "cross.case")
                }
                .accessibilityIdentifier("home.recovery")
            }
            Section("This device") {
                CrashReportsToggle(session: model.session)
                Button {
                    reportProblem?()
                } label: {
                    Label { Text(verbatim: ReportWords.title) } icon: { Image(systemName: "exclamationmark.bubble") }
                }
                .accessibilityIdentifier("home.reportProblem")
                Link(destination: AppLanguage.privacyPolicyURL()) {
                    Label("Privacy Policy", systemImage: "hand.raised")
                }
                .accessibilityIdentifier("home.privacyPolicy")
                NavigationLink {
                    MyReportsView(client: model.client)
                } label: {
                    Label { Text(verbatim: ReportWords.mine) } icon: { Image(systemName: "person.crop.rectangle.stack") }
                }
                .accessibilityIdentifier("home.myReports")
            }
            if let q = model.queue {
                Section("Processing") {
                    LabeledContent("Queue") {
                        (q.pausedAll ? Text("Paused") : Text("Running"))
                            .foregroundStyle(q.pausedAll ? Color.brass : .green)
                    }
                    LabeledContent("Waiting", value: q.rows.reduce(0) { $0 + $1.waiting }, format: .number)
                    LabeledContent("Running", value: q.rows.reduce(0) { $0 + $1.running }, format: .number)
                    LabeledContent("Needs attention", value: model.attentionCount, format: .number)
                    let paused = q.rows.filter(\.info.paused)
                    if !paused.isEmpty {
                        LabeledContent("Paused stages", value: paused.map { $0.info.title() }.formatted(.list(type: .and)))
                    }
                    if let cpu = q.health?.cpu?.pct {
                        LabeledContent("CPU", value: (cpu / 100).formatted(.percent.precision(.fractionLength(0)).locale(AppLanguage.locale)))
                    }
                }
            }
            if let c = model.cluster {
                Section("Machines") {
                    let approved = c.nodes.filter { $0.group == .approved }
                    LabeledContent("Online", value: String(localized: "\(approved.filter(\.online).count) of \(approved.count)"))
                    if !model.asking.isEmpty {
                        LabeledContent("Asking to join", value: model.asking.count, format: .number)
                    }
                }
            }
        }
        .maktabaSurface()
        .overlay {
            if !model.loaded { ProgressView() }
        }
        .navigationTitle(model.session.current?.name ?? String(localized: "Home"))
        .refreshable { await model.load() }
        .toolbar { AccountMenu() }
    }

    private var updatesSummary: String {
        guard let o = model.updates else { return model.statusProblems[.updates] == nil ? "…" : String(localized: "Not available") }
        if let run = o.activeRun { return String(localized: "Updating to \(run.version)") }
        if !o.blockedReleases.isEmpty { return String(localized: "\(o.blockedReleases.count) blocked") }
        if let target = o.plan.target { return String(localized: "\(target.version) available") }
        return String(localized: "Up to date")
    }

    private var processesSummary: String {
        guard let doc = model.processes else { return model.statusProblems[.processes] == nil ? "…" : String(localized: "Not available") }
        guard doc.available else { return String(localized: "Supervisor not reachable") }
        let troubled = doc.processes.filter { $0.crashLoop || ["failed", "backoff", "unhealthy"].contains($0.state) }
        let running = doc.processes.filter { $0.state == "running" }.count
        return troubled.isEmpty ? String(localized: "\(running) running") : String(localized: "\(troubled.count) need attention")
    }
}

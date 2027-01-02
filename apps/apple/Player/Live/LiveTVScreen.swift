import MaktabaKit
import SwiftUI

/// The Live TV section's first screen (FR-21, FR-22): **Now** (every channel with what is on,
/// its progress and what is next: a list on a phone, a grid on a tablet or the Mac) and
/// **Guide** (channels × time). Tapping a channel, or Watch on what is on now, opens the live
/// player (`PlayerRoute.channel`). Shown only when the person may watch a channel
/// (`LiveSectionGate`).
struct LiveTVScreen: View {
    let context: PlayerContext

    enum Mode: String, Hashable { case now, guide }

    @State private var model: LiveModel
    /// A channel opened from a programme's sheet (Watch).
    @State private var watching: String?
    /// Now or Guide; a UI test may open on the guide (`ShellLaunch.liveMode`).
    @SceneStorage("live.mode") private var mode = ShellLaunch.liveMode().flatMap(Mode.init(rawValue:)) ?? .now
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.playerPush) private var push
    /// Whether Live TV was off when the screen came into view (story 51.11): decided as it
    /// opens, so a screen already open is not torn down when Live TV goes off; its next call
    /// answers 409 `component_off` and says so.
    @State private var openedOff: Bool

    /// `model`: the one the Mac's shell keeps while another section is in view (story 13.16).
    init(context: PlayerContext, model: LiveModel? = nil) {
        self.context = context
        _model = State(initialValue: model ?? LiveModel())
        _openedOff = State(initialValue: !context.session.capabilities.current.isOn(.liveTV))
    }
    /// The launch's `-maktaba-live` was applied (once a process: the person's own taps then
    /// stay). A scene restored from the last run brings its own `live.mode`, which wins over
    /// the default above: on CI a guide test opened on Now after an earlier test left it there.
    @MainActor private static var launchModeApplied = false

    var body: some View {
        Group {
            if openedOff {
                off
            } else {
                live
            }
        }
        // decided again each time the screen comes into view (the tab chosen again)
        .onAppear { openedOff = !context.session.capabilities.current.isOn(.liveTV) }
        // opened before the home first said what is on (a slow home, a launch into Live TV):
        // that first answer decides, once; a later change leaves the open screen as it is
        .onChange(of: context.session.capabilities.answered) { _, answered in
            if answered { openedOff = !context.session.capabilities.current.isOn(.liveTV) }
        }
    }

    /// Live TV is off on the home (story 51.11): an admin reads so, with a button to the
    /// Components page (a viewer has no Live TV section; should one reach it, the 409's words).
    private var off: some View {
        Group {
            if context.session.capabilities.current.isAdmin {
                FeatureOffNote(.liveTV, home: context.client.home)
            } else {
                Text(verbatim: ErrorStrings.forPreferredLanguages().text(.off))
                    .foregroundStyle(Color.mktMuted)
                    .padding(MaktabaTokens.Spacing.s5)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .maktabaSurface()
        .navigationTitle(Text(PlayerSection.liveTV.title))
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("screen.liveTV")
    }

    private var live: some View {
        VStack(spacing: 0) {
            Picker(selection: $mode) {
                Text("Now", tableName: "Live", comment: "Live TV: what is on now on every channel").tag(Mode.now)
                Text("Guide", tableName: "Live", comment: "Live TV: the programme guide").tag(Mode.guide)
            } label: {
                Text("View", tableName: "Live", comment: "Live TV: choose Now or Guide")
            }
            .pickerStyle(.segmented)
            .frame(maxWidth: 420)
            .padding(.horizontal, MaktabaTokens.Spacing.s4)
            .padding(.vertical, MaktabaTokens.Spacing.s2)
            .accessibilityIdentifier("live.mode")

            content
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .maktabaSurface()
        .navigationTitle(Text(PlayerSection.liveTV.title))
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("screen.liveTV")
        .navigationDestination(item: $watching) { ChannelScreen(context: context, id: $0) }
        .sheet(item: Binding(get: { model.programme }, set: { model.programme = $0 })) { block in
            LiveProgrammeSheet(block: block, channel: model.channels.first { $0.id == block.channelID },
                               watch: { watching = $0 }, open: push)
        }
        .onAppear {
            guard !Self.launchModeApplied else { return }
            Self.launchModeApplied = true
            if let launch = ShellLaunch.liveMode().flatMap(Mode.init(rawValue:)) { mode = launch }
        }
        .task(id: sizeClass) {
            model.hours = sizeClass == .regular ? 6 : 3
            await model.keepFresh(context.client)
        }
    }

    @ViewBuilder private var content: some View {
        if model.loading && model.now.isEmpty {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let problem = model.problem, model.now.isEmpty {
            HomeErrorView(problem, video: false) { _ in Task { await model.load(context.client) } }
        } else if model.channels.isEmpty {
            ContentUnavailableView {
                Label { Text("No channels yet", tableName: "Live", comment: "Live TV with no channel to watch") }
                    icon: { Image(systemName: PlayerSection.liveTV.systemImage) }
            } description: {
                Text("Channels show here once the home shares one with you.", tableName: "Live",
                     comment: "Live TV with no channel: why, and when that changes")
            }
            .accessibilityIdentifier("live.empty")
        } else if mode == .now {
            LiveNowView(model: model, client: context.client)
        } else {
            LiveGuideView(model: model, client: context.client)
        }
    }
}

// MARK: Now

/// Every channel with what is on: a list on a phone, a grid of cards when there is room.
struct LiveNowView: View {
    let model: LiveModel
    let client: APIClient

    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        // the progress bars move on their own, a little every half minute
        TimelineView(.periodic(from: .now, by: 30)) { context in
            if sizeClass == .regular {
                ScrollView {
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 320), spacing: MaktabaTokens.Spacing.s4)],
                              spacing: MaktabaTokens.Spacing.s4) {
                        ForEach(model.channels) { channel in
                            NavigationLink(value: PlayerRoute.channel(id: channel.id)) {
                                LiveChannelRow(channel: channel, now: model.onNow(channel.id), at: context.date,
                                               logo: client.channelLogoURL(channel))
                                    .padding(MaktabaTokens.Spacing.s4)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .background(Color.mktSurface, in: .rect(cornerRadius: MaktabaTokens.Radius.lg))
                            }
                            .buttonStyle(.plain)
                            .accessibilityIdentifier("live.channel.\(channel.id)")
                        }
                    }
                    .padding(MaktabaTokens.Spacing.s4)
                }
                .accessibilityIdentifier("live.now")
            } else {
                List(model.channels) { channel in
                    NavigationLink(value: PlayerRoute.channel(id: channel.id)) {
                        LiveChannelRow(channel: channel, now: model.onNow(channel.id), at: context.date,
                                       logo: client.channelLogoURL(channel))
                    }
                    .listRowBackground(Color.mktSurface)
                    .accessibilityIdentifier("live.channel.\(channel.id)")
                }
                .listStyle(.plain)
                .maktabaSurface()
                .accessibilityIdentifier("live.now")
            }
        }
    }
}

/// One channel on Now: its logo, number and name, what is on with its progress, what is next.
struct LiveChannelRow: View {
    let channel: LiveChannel
    let now: ChannelNow?
    let at: Date
    let logo: URL?

    var body: some View {
        HStack(alignment: .top, spacing: MaktabaTokens.Spacing.s3) {
            ChannelLogo(name: channel.name, number: channel.number, logo: logo, size: 52)
            VStack(alignment: .leading, spacing: MaktabaTokens.Spacing.s1) {
                Text(verbatim: "\(channel.number.formatted(.number.locale(AppLanguage.locale))) · \(channel.name)")
                    .font(.maktabaBody(MaktabaTokens.TypeSize.sm, weight: .semibold))
                    .foregroundStyle(Color.mktBrassText)
                    .lineLimit(1)
                if let current = now?.current {
                    Text(verbatim: current.displayTitle())
                        .font(.maktabaBody(MaktabaTokens.TypeSize.base, weight: .medium))
                        .foregroundStyle(Color.mktText)
                        .lineLimit(2)
                    LiveProgress(block: current, at: at)
                } else {
                    Text("Nothing scheduled", tableName: "Live", comment: "Live TV: a channel with nothing on now")
                        .font(.maktabaBody(MaktabaTokens.TypeSize.base))
                        .foregroundStyle(Color.mktMuted)
                }
                if let next = now?.next {
                    LiveNextLine(block: next)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, MaktabaTokens.Spacing.s1)
        .contentShape(.rect)
        .accessibilityElement(children: .combine)
    }
}

/// What is on's progress: start, a brass bar, stop. VoiceOver reads the percent.
struct LiveProgress: View {
    let block: GuideBlock
    let at: Date

    var body: some View {
        HStack(spacing: MaktabaTokens.Spacing.s2) {
            Text(block.start, format: .dateTime.hour().minute())
            ProgressView(value: block.progress(at: at))
                .tint(.brass)
                .accessibilityLabel(Text("\(Int((block.progress(at: at) * 100).rounded()))% through", tableName: "Live",
                                         comment: "Live TV: how far into the programme on now, spoken"))
            Text(block.stop, format: .dateTime.hour().minute())
        }
        .font(.maktabaBody(12))
        .foregroundStyle(Color.mktMuted)
        .accessibilityIdentifier("live.progress")
    }
}

/// "Next: 21:30 Tafsir".
struct LiveNextLine: View {
    let block: GuideBlock

    var body: some View {
        Text("Next: \(block.start.formatted(Date.FormatStyle(date: .omitted, time: .shortened).locale(AppLanguage.locale))) \(block.displayTitle())", tableName: "Live",
             comment: "Live TV: what is on next, its start time then its title")
            .font(.maktabaBody(MaktabaTokens.TypeSize.sm))
            .foregroundStyle(Color.mktMuted)
            .lineLimit(1)
    }
}

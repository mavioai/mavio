#if os(iOS)
    import AVFoundation
    import MavioKit
    import MavioUI
    import SwiftUI
    import UIKit

    /// Signs a TV in as the Mavio account signed in here (RFC 8628): the
    /// camera reads the QR code of the link page the TV shows, or the code
    /// it shows is typed, and once the account approves, the TV signs in.
    ///
    /// The camera fills the screen with a viewfinder over it; typing shows
    /// the code's eight characters in boxes; approving shows what the code
    /// signs in, as which account, before the answer.
    public struct SignInTVView: View {
        /// The link the app was opened with, which skips the camera.
        let opened: String?
        @Environment(AppModel.self) private var model
        @Environment(\.theme) private var theme
        @Environment(\.dismiss) private var dismiss
        @Environment(\.openURL) private var openURL
        @State private var step = Step.scanning
        @State private var camera = CameraAccess.unknown
        /// Whether the system has paused the camera, as while the device is
        /// locked or another app records.
        @State private var paused = false
        @State private var typing = false
        @State private var typed = ""
        @FocusState private var fieldFocused: Bool
        /// What the camera read that is not a code, shown for a moment
        /// while the camera keeps reading.
        @State private var rejected: String?
        @State private var failure: String?
        /// The code mavio.dev did not know, which the camera, still seeing
        /// it, does not look up again.
        @State private var unknown: String?
        /// Counts the codes the camera read, for the haptic.
        @State private var reads = 0
        @State private var busy = false

        /// Where signing the TV in is.
        enum Step {
            /// Reading the QR code, or typing the code.
            case scanning
            /// Looking the code up at mavio.dev.
            case checking
            /// Asking to approve what the code signs in.
            case confirming(LinkRequest)
            /// The code was approved or denied.
            case answered(approved: Bool)
            /// The device has no Mavio account to sign the TV in as.
            case needsAccount

            /// The page the step shows, for transitions between them.
            var page: Int {
                switch self {
                case .scanning, .checking: 0
                case .confirming: 1
                case .answered: 2
                case .needsAccount: 3
                }
            }
        }

        /// Signing a TV in from the camera, or from the link the app was
        /// opened with, such as `https://mavio.dev/link?code=WDJB-MJHT`.
        public init(opened: String? = nil) { self.opened = opened }

        /// The view's content.
        public var body: some View {
            ZStack {
                if showsCamera {
                    cameraPage.transition(.opacity)
                } else {
                    page.transition(.opacity)
                }
            }
            .animation(.smooth(duration: 0.3), value: step.page)
            .animation(.smooth(duration: 0.3), value: showsCamera)
            .tint(theme.colors.accent)
            .sensoryFeedback(.success, trigger: reads)
            .task { await start() }
            .task(id: rejected) {
                guard rejected != nil else { return }
                try? await Task.sleep(for: .seconds(2))
                rejected = nil
            }
        }

        /// Whether the camera's page shows: reading, or looking up what it
        /// read.
        private var showsCamera: Bool {
            guard camera == .granted, !typing else { return false }
            switch step {
            case .scanning, .checking: return true
            default: return false
            }
        }

        private var checking: Bool {
            if case .checking = step { true } else { false }
        }

        // MARK: - The camera

        private var cameraPage: some View {
            GeometryReader { geo in
                let side = min(geo.size.width * 0.7, 300)
                let hole = CGRect(
                    x: (geo.size.width - side) / 2, y: geo.size.height * 0.42 - side / 2,
                    width: side, height: side)
                ZStack(alignment: .topLeading) {
                    QRScanner(read: read, failed: { camera = .missing }, paused: { paused = $0 })
                    Viewfinder(hole: hole, radius: 28)
                        .fill(.black.opacity(0.6), style: FillStyle(eoFill: true))
                        .allowsHitTesting(false)
                    Brackets(radius: 32, length: 46)
                        .stroke(
                            checking ? theme.colors.success : .white,
                            style: StrokeStyle(lineWidth: 5, lineCap: .round, lineJoin: .round)
                        )
                        .frame(width: side + 10, height: side + 10)
                        .scaleEffect(checking ? 0.94 : 1)
                        .position(x: hole.midX, y: hole.midY)
                        .animation(.spring(duration: 0.35, bounce: 0.4), value: checking)
                    if paused {
                        pausedBadge
                            .frame(width: side - 32)
                            .position(x: hole.midX, y: hole.midY)
                    } else if checking {
                        ProgressView()
                            .controlSize(.large)
                            .tint(.white)
                            .position(x: hole.midX, y: hole.midY)
                    } else {
                        ScanLine(width: side - 40, travel: side - 56)
                            .position(x: hole.midX, y: hole.midY)
                    }
                    cameraHint
                        .frame(width: geo.size.width - 2 * MavioSpacing.s32)
                        .position(x: geo.size.width / 2, y: hole.maxY + 44)
                }
            }
            .ignoresSafeArea()
            .overlay(alignment: .top) {
                ZStack {
                    Text(MavioStrings.linkScanTitle)
                        .type(theme.type.headline)
                        .foregroundStyle(.white)
                        .padding(.horizontal, 64)
                        .multilineTextAlignment(.center)
                    HStack {
                        closeButton(over: true)
                        Spacer()
                    }
                }
                .padding(.horizontal, MavioSpacing.s16)
                .padding(.top, MavioSpacing.s16)
            }
            .overlay(alignment: .bottom) {
                Button {
                    failure = nil
                    typing = true
                } label: {
                    Text(MavioStrings.linkEnterCode)
                }
                .buttonStyle(MavioButtonStyle(.artworkSecondary, large: true))
                .padding(.bottom, MavioSpacing.s32)
                .disabled(checking)
            }
            .background(.black)
            .environment(\.colorScheme, .dark)
        }

        /// Under the viewfinder: what the camera read that is no code, a
        /// code mavio.dev did not know, else what to do.
        @ViewBuilder private var cameraHint: some View {
            if let message = rejected ?? failure {
                Text(message)
                    .type(theme.type.callout)
                    .fontWeight(.medium)
                    .foregroundStyle(.white)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, MavioSpacing.s16)
                    .padding(.vertical, MavioSpacing.s8)
                    .background(theme.colors.danger.opacity(0.85), in: .capsule)
                    .transition(.scale(scale: 0.9).combined(with: .opacity))
            } else {
                Text(checking ? MavioStrings.linkChecking : MavioStrings.linkScan)
                    .type(theme.type.callout)
                    .foregroundStyle(.white.opacity(0.85))
                    .multilineTextAlignment(.center)
                    .contentTransition(.opacity)
            }
        }

        private var pausedBadge: some View {
            VStack(spacing: MavioSpacing.s8) {
                Icon("pause", fill: true, size: 28)
                Text(MavioStrings.linkCameraPaused)
                    .type(theme.type.callout)
                    .multilineTextAlignment(.center)
            }
            .foregroundStyle(.white)
            .padding(MavioSpacing.s16)
            .glass(in: RoundedRectangle(cornerRadius: MavioRadius.xl))
        }

        // MARK: - The other pages

        private var page: some View {
            VStack(spacing: 0) {
                pageBar
                ScrollView {
                    VStack(spacing: MavioSpacing.s24) {
                        pageContent
                    }
                    .padding(.horizontal, MavioSpacing.s24)
                    .padding(.top, MavioSpacing.s24)
                    .padding(.bottom, MavioSpacing.s16)
                    .frame(maxWidth: 480)
                    .frame(maxWidth: .infinity)
                }
                .scrollBounceBehavior(.basedOnSize)
                pageActions
                    .padding(.horizontal, MavioSpacing.s24)
                    .padding(.bottom, MavioSpacing.s16)
                    .frame(maxWidth: 480)
            }
            .background(theme.colors.background.ignoresSafeArea())
        }

        /// The bar over a page: its title, and closing it or going back to
        /// the camera.
        private var pageBar: some View {
            ZStack {
                Text(MavioStrings.linkSignInTv)
                    .type(theme.type.headline)
                    .foregroundStyle(theme.colors.textPrimary)
                HStack {
                    switch step {
                    case .scanning, .checking, .needsAccount:
                        if typing && camera == .granted {
                            Button {
                                failure = nil
                                typing = false
                            } label: {
                                Icon("back", size: 20)
                            }
                            .buttonStyle(.circle)
                            .accessibilityLabel(MavioStrings.linkScanCode)
                        } else {
                            closeButton(over: false)
                        }
                    case .confirming, .answered:
                        EmptyView()
                    }
                    Spacer()
                }
            }
            .frame(minHeight: 44)
            .padding(.horizontal, MavioSpacing.s16)
            .padding(.top, MavioSpacing.s16)
        }

        @ViewBuilder private var pageContent: some View {
            switch step {
            case .scanning, .checking:
                typingContent
            case .confirming(let request):
                confirmingContent(request)
            case .answered(let approved):
                Emblem(
                    icon: approved ? "check" : "close",
                    tint: approved ? theme.colors.success : theme.colors.textSecondary,
                    solid: approved)
                titled(
                    approved ? MavioStrings.linkApproved : MavioStrings.linkDenied,
                    detail: approved ? MavioStrings.linkApprovedDetail : nil)
            case .needsAccount:
                Emblem(icon: "profile", tint: theme.colors.textSecondary)
                titled(MavioStrings.linkNeedsAccount, detail: nil)
            }
        }

        @ViewBuilder private var pageActions: some View {
            switch step {
            case .scanning, .checking:
                VStack(spacing: MavioSpacing.s12) {
                    Button(action: submit) {
                        ZStack {
                            Text(MavioStrings.actionContinue).opacity(checking ? 0 : 1)
                            if checking { ProgressView().tint(theme.colors.onButton) }
                        }
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(MavioButtonStyle(.primary, large: true))
                    .disabled(typed.count < 8 || checking)
                    if camera == .denied {
                        Button {
                            if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                        } label: {
                            Text(MavioStrings.linkOpenSettings).frame(maxWidth: .infinity)
                        }
                        .buttonStyle(MavioButtonStyle(.secondary, large: true))
                    }
                }
            case .confirming(let request):
                VStack(spacing: MavioSpacing.s12) {
                    Button {
                        answer(request, approve: true)
                    } label: {
                        ZStack {
                            Text(MavioStrings.authSignIn).opacity(busy ? 0 : 1)
                            if busy { ProgressView().tint(theme.colors.onButton) }
                        }
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(MavioButtonStyle(.primary, large: true))
                    Button {
                        answer(request, approve: false)
                    } label: {
                        Text(MavioStrings.actionCancel).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(MavioButtonStyle(.secondary, large: true))
                }
                .disabled(busy)
            case .answered, .needsAccount:
                Button {
                    dismiss()
                } label: {
                    Text(MavioStrings.actionDone).frame(maxWidth: .infinity)
                }
                .buttonStyle(MavioButtonStyle(.primary, large: true))
            }
        }

        private func closeButton(over camera: Bool) -> some View {
            Button {
                dismiss()
            } label: {
                Icon("close", size: 18)
            }
            .buttonStyle(camera ? MavioButtonStyle(.artworkCircle) : MavioButtonStyle(.circle))
            .accessibilityLabel(MavioStrings.actionClose)
        }

        /// A page's title, and what it means under it.
        private func titled(_ title: String, detail: String?) -> some View {
            VStack(spacing: MavioSpacing.s8) {
                Text(title)
                    .type(theme.type.title2)
                    .foregroundStyle(theme.colors.textPrimary)
                if let detail {
                    Text(detail)
                        .type(theme.type.callout)
                        .foregroundStyle(theme.colors.textSecondary)
                }
            }
            .multilineTextAlignment(.center)
            .fixedSize(horizontal: false, vertical: true)
        }

        // MARK: - Typing the code

        @ViewBuilder private var typingContent: some View {
            Emblem(icon: "television", tint: theme.colors.accent)
            titled(MavioStrings.linkTypeTitle, detail: MavioStrings.linkTypeDetail)
            CodeBoxes(code: typed, active: fieldFocused && !checking)
                .overlay {
                    // The field the boxes show, which the keyboard types in.
                    TextField(MavioStrings.linkCode, text: $typed)
                        .focused($fieldFocused)
                        .textInputAutocapitalization(.characters)
                        .autocorrectionDisabled()
                        .keyboardType(.asciiCapable)
                        .submitLabel(.continue)
                        .onSubmit(submit)
                        .foregroundStyle(.clear)
                        .tint(.clear)
                        .opacity(0.02)
                        .accessibilityLabel(MavioStrings.linkCode)
                }
                .onTapGesture { fieldFocused = true }
                .disabled(checking)
                .onChange(of: typed) { _, new in
                    let code = String(new.uppercased().filter { $0.isASCII && ($0.isLetter || $0.isNumber) }.prefix(8))
                    if code != new { typed = code }
                    if code.count == 8, code == new { submit() }
                }
                .onAppear { fieldFocused = true }
            if let failure {
                notice(failure, icon: "error", tint: theme.colors.danger)
            } else if camera == .denied {
                notice(MavioStrings.linkNoCamera, icon: "info", tint: theme.colors.textSecondary)
            } else if camera == .missing {
                notice(MavioStrings.linkNoCameraDevice, icon: "info", tint: theme.colors.textSecondary)
            }
        }

        private func notice(_ text: String, icon: String, tint: Color) -> some View {
            HStack(alignment: .firstTextBaseline, spacing: MavioSpacing.s8) {
                Icon(icon, size: 16).alignmentGuide(.firstTextBaseline) { $0[.bottom] - 3 }
                Text(text)
                    .type(theme.type.callout)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .foregroundStyle(tint)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(MavioSpacing.s12)
            .background(tint.opacity(0.1), in: RoundedRectangle(cornerRadius: MavioRadius.lg))
        }

        // MARK: - Approving it

        @ViewBuilder private func confirmingContent(_ request: LinkRequest) -> some View {
            Emblem(icon: "television", tint: theme.colors.accent)
            titled(MavioStrings.linkConfirmTitle, detail: nil)
            VStack(spacing: 0) {
                detailRow(MavioStrings.linkCode) {
                    Text(request.userCode)
                        .font(.system(size: 20, weight: .semibold, design: .monospaced))
                        .foregroundStyle(theme.colors.textPrimary)
                }
                Divider().overlay(theme.colors.border)
                detailRow(MavioStrings.linkAccount) {
                    Text(model.account?.name ?? "")
                        .type(theme.type.body)
                        .foregroundStyle(theme.colors.textPrimary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                Divider().overlay(theme.colors.border)
                detailRow(MavioStrings.linkAccess) {
                    Text(
                        request.serverName.isEmpty
                            ? MavioStrings.linkAccessAll : MavioStrings.linkAccessServer(server: request.serverName)
                    )
                    .type(theme.type.body)
                    .foregroundStyle(theme.colors.textPrimary)
                    .multilineTextAlignment(.trailing)
                }
            }
            .padding(.horizontal, MavioSpacing.s16)
            .background(theme.colors.surfaceRaised, in: RoundedRectangle(cornerRadius: MavioRadius.xl))
            .overlay(RoundedRectangle(cornerRadius: MavioRadius.xl).strokeBorder(theme.colors.border))
            if let failure {
                notice(failure, icon: "error", tint: theme.colors.danger)
            } else {
                notice(MavioStrings.linkWarning, icon: "lock", tint: theme.colors.textSecondary)
            }
        }

        private func detailRow<Value: View>(_ label: String, @ViewBuilder value: () -> Value) -> some View {
            HStack(spacing: MavioSpacing.s16) {
                Text(label)
                    .type(theme.type.callout)
                    .foregroundStyle(theme.colors.textSecondary)
                Spacer(minLength: 0)
                value()
            }
            .frame(minHeight: 52)
        }

        // MARK: - Actions

        /// Checks the link the app was opened with, else whether the camera
        /// may read codes, asking the first time.
        private func start() async {
            guard model.account != nil else {
                step = .needsAccount
                return
            }
            if let opened {
                if let code = model.client.linkCodeIn(text: opened) {
                    await check(code)
                } else {
                    failure = MavioStrings.linkNotACode
                }
            }
            guard camera == .unknown else { return }
            camera = await QRScanner.access()
        }

        /// Text the camera read: a TV's code is looked up, anything else is
        /// said not to be one while the camera keeps reading.
        private func read(_ text: String) {
            guard case .scanning = step, !typing, rejected == nil else { return }
            if let code = model.client.linkCodeIn(text: text) {
                guard code != unknown else { return }
                reads += 1
                Task { await check(code) }
            } else {
                rejected = MavioStrings.linkNotACode
            }
        }

        private func submit() {
            guard case .scanning = step, typed.count == 8 else { return }
            if let code = model.client.linkCodeIn(text: typed) {
                fieldFocused = false
                Task { await check(code) }
            } else {
                failure = MavioStrings.linkUnknown
            }
        }

        /// Looks the code up, asking to approve it once mavio.dev knows it.
        private func check(_ code: String) async {
            failure = nil
            step = .checking
            do {
                step = .confirming(try await model.client.checkLink(userCode: code))
            } catch CoreError.NotFound {
                unknown = code
                failure = MavioStrings.linkUnknown
                step = .scanning
            } catch let e as CoreError where e.isUnauthenticated {
                step = .needsAccount
            } catch {
                failure = error.reason
                step = .scanning
            }
        }

        /// Approves or denies the code.
        private func answer(_ request: LinkRequest, approve: Bool) {
            busy = true
            failure = nil
            Task {
                defer { busy = false }
                do {
                    try await model.client.answerLink(userCode: request.userCode, approve: approve)
                    step = .answered(approved: approve)
                } catch CoreError.NotFound {
                    failure = MavioStrings.linkUnknown
                    step = .scanning
                } catch {
                    failure = error.reason
                }
            }
        }
    }

    /// Whether the app may use the camera.
    enum CameraAccess {
        /// Not known yet.
        case unknown
        /// The camera may read codes.
        case granted
        /// The person did not allow the camera, which Settings can.
        case denied
        /// The device has no camera that reads codes.
        case missing
    }

    // MARK: - Drawing

    /// The page's icon in rings of its tint; solid fills the inner ring,
    /// as the answer approved does, and springs in.
    private struct Emblem: View {
        let icon: String
        let tint: Color
        var solid = false
        @State private var shown = false
        @Environment(\.accessibilityReduceMotion) private var reduceMotion

        var body: some View {
            ZStack {
                Circle().fill(tint.opacity(0.08)).frame(width: 120, height: 120)
                Circle().fill(solid ? tint : tint.opacity(0.16)).frame(width: 84, height: 84)
                Icon(icon, fill: !solid, size: 40).foregroundStyle(solid ? .white : tint)
            }
            .scaleEffect(shown || reduceMotion ? 1 : 0.6)
            .opacity(shown || reduceMotion ? 1 : 0)
            .onAppear {
                withAnimation(.spring(duration: 0.5, bounce: 0.45)) { shown = true }
            }
            .accessibilityHidden(true)
        }
    }

    /// The code's eight characters in boxes, four and four as the TV shows
    /// them, the next to type outlined.
    private struct CodeBoxes: View {
        let code: String
        let active: Bool
        @Environment(\.theme) private var theme

        var body: some View {
            let chars = Array(code)
            HStack(spacing: 6) {
                ForEach(0..<8, id: \.self) { i in
                    if i == 4 {
                        Capsule()
                            .fill(theme.colors.textTertiary)
                            .frame(width: 10, height: 3)
                            .padding(.horizontal, 2)
                    }
                    let current = active && i == min(chars.count, 7) && chars.count < 8
                    Text(i < chars.count ? String(chars[i]) : "")
                        .font(.system(size: 24, weight: .semibold, design: .monospaced))
                        .foregroundStyle(theme.colors.textPrimary)
                        .frame(width: 34, height: 48)
                        .background(theme.colors.fill, in: RoundedRectangle(cornerRadius: 10))
                        .overlay {
                            RoundedRectangle(cornerRadius: 10)
                                .strokeBorder(current ? theme.colors.accent : .clear, lineWidth: 2)
                        }
                        .animation(.smooth(duration: 0.15), value: current)
                }
            }
            .accessibilityHidden(true)
        }
    }

    /// The dimmed camera around the viewfinder's hole, filled even-odd.
    private struct Viewfinder: Shape {
        let hole: CGRect
        let radius: CGFloat

        func path(in rect: CGRect) -> Path {
            var path = Path(rect)
            path.addRoundedRect(in: hole, cornerSize: CGSize(width: radius, height: radius), style: .continuous)
            return path
        }
    }

    /// The viewfinder's four rounded corners.
    private struct Brackets: Shape {
        let radius: CGFloat
        let length: CGFloat

        func path(in r: CGRect) -> Path {
            var p = Path()
            // Each corner: a straight edge, the arc, the other edge.
            let corners: [(CGPoint, CGPoint, CGPoint, Double)] = [
                (
                    CGPoint(x: r.minX, y: r.minY + length), CGPoint(x: r.minX + radius, y: r.minY + radius),
                    CGPoint(x: r.minX + length, y: r.minY), 180
                ),
                (
                    CGPoint(x: r.maxX - length, y: r.minY), CGPoint(x: r.maxX - radius, y: r.minY + radius),
                    CGPoint(x: r.maxX, y: r.minY + length), 270
                ),
                (
                    CGPoint(x: r.maxX, y: r.maxY - length), CGPoint(x: r.maxX - radius, y: r.maxY - radius),
                    CGPoint(x: r.maxX - length, y: r.maxY), 0
                ),
                (
                    CGPoint(x: r.minX + length, y: r.maxY), CGPoint(x: r.minX + radius, y: r.maxY - radius),
                    CGPoint(x: r.minX, y: r.maxY - length), 90
                ),
            ]
            for (start, center, end, angle) in corners {
                p.move(to: start)
                p.addArc(
                    center: center, radius: radius, startAngle: .degrees(angle),
                    endAngle: .degrees(angle + 90), clockwise: false)
                p.addLine(to: end)
            }
            return p
        }
    }

    /// A line of light sweeping down and up the viewfinder while it reads.
    private struct ScanLine: View {
        let width: CGFloat
        let travel: CGFloat
        @State private var down = false
        @Environment(\.theme) private var theme
        @Environment(\.accessibilityReduceMotion) private var reduceMotion

        var body: some View {
            if !reduceMotion {
                Capsule()
                    .fill(
                        LinearGradient(
                            colors: [.clear, theme.colors.accent, .white, theme.colors.accent, .clear],
                            startPoint: .leading, endPoint: .trailing)
                    )
                    .frame(width: width, height: 3)
                    .shadow(color: theme.colors.accent, radius: 8)
                    .offset(y: down ? travel / 2 : -travel / 2)
                    .onAppear {
                        withAnimation(.easeInOut(duration: 1.8).repeatForever(autoreverses: true)) { down = true }
                    }
                    .allowsHitTesting(false)
            }
        }
    }

    // MARK: - The camera

    /// The camera's view, reporting the text of every QR code it reads.
    struct QRScanner: UIViewRepresentable {
        /// Called with the text of each QR code read.
        let read: (String) -> Void
        /// Called when the camera cannot be used after all.
        let failed: () -> Void
        /// Called when the system pauses the camera, and when it resumes.
        let paused: (Bool) -> Void

        /// Whether the device has a camera the app may use, asking the
        /// first time.
        static func access() async -> CameraAccess {
            guard AVCaptureDevice.default(for: .video) != nil else { return .missing }
            switch AVCaptureDevice.authorizationStatus(for: .video) {
            case .authorized: return .granted
            case .notDetermined: return await AVCaptureDevice.requestAccess(for: .video) ? .granted : .denied
            default: return .denied
            }
        }

        func makeUIView(context: Context) -> ScannerView {
            let view = ScannerView()
            view.read = read
            view.paused = paused
            if !view.configure() { Task { failed() } }
            return view
        }

        func updateUIView(_ view: ScannerView, context: Context) {
            view.read = read
            view.paused = paused
        }

        static func dismantleUIView(_ view: ScannerView, coordinator: ()) {
            view.stop()
        }
    }

    /// Shows what the camera sees and reads QR codes in it.
    final class ScannerView: UIView, AVCaptureMetadataOutputObjectsDelegate {
        var read: ((String) -> Void)?
        var paused: ((Bool) -> Void)?
        private let capture = Capture()
        private var observers: [NSObjectProtocol] = []

        override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }

        private var preview: AVCaptureVideoPreviewLayer? { layer as? AVCaptureVideoPreviewLayer }

        /// Connects the camera to the view and starts it; false when it
        /// cannot be used.
        func configure() -> Bool {
            let session = capture.session
            guard let device = AVCaptureDevice.default(for: .video),
                let input = try? AVCaptureDeviceInput(device: device), session.canAddInput(input)
            else { return false }
            session.addInput(input)
            let output = AVCaptureMetadataOutput()
            guard session.canAddOutput(output) else { return false }
            session.addOutput(output)
            output.setMetadataObjectsDelegate(self, queue: .main)
            guard output.availableMetadataObjectTypes.contains(.qr) else { return false }
            output.metadataObjectTypes = [.qr]
            preview?.session = session
            preview?.videoGravity = .resizeAspectFill
            let center = NotificationCenter.default
            observers = [
                center.addObserver(forName: AVCaptureSession.wasInterruptedNotification, object: session, queue: .main)
                {
                    [weak self] _ in MainActor.assumeIsolated { self?.paused?(true) }
                },
                center.addObserver(
                    forName: AVCaptureSession.interruptionEndedNotification, object: session, queue: .main
                ) {
                    [weak self] _ in MainActor.assumeIsolated { self?.paused?(false) }
                },
            ]
            capture.start()
            return true
        }

        /// Stops the camera.
        func stop() {
            for observer in observers { NotificationCenter.default.removeObserver(observer) }
            observers = []
            capture.stop()
        }

        nonisolated func metadataOutput(
            _ output: AVCaptureMetadataOutput, didOutput metadataObjects: [AVMetadataObject],
            from connection: AVCaptureConnection
        ) {
            let texts = metadataObjects.compactMap { ($0 as? AVMetadataMachineReadableCodeObject)?.stringValue }
            // The delegate is called on the main queue.
            MainActor.assumeIsolated {
                for text in texts { read?(text) }
            }
        }
    }

    /// The capture session, started and stopped off the main thread, where
    /// it blocks.
    private final class Capture: @unchecked Sendable {
        let session = AVCaptureSession()
        private let queue = DispatchQueue(label: "dev.mavio.qr-scanner")

        func start() { queue.async { self.session.startRunning() } }
        func stop() { queue.async { self.session.stopRunning() } }
    }
#endif

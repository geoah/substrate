import ImageIO
import SubstrateUI
import SwiftUI
import TodayCore
import UniformTypeIdentifiers

#if os(macOS)
@preconcurrency import ScreenCaptureKit
#else
import PhotosUI
#endif

/// File access and window selection stay here. Only an explicit Attach
/// sends the reviewed image to the app's authenticated effect.
struct TaskEvidenceControls: View {
    @Environment(\.pane) private var pane
    let target: EvidenceTarget
    let context: TaskInlineContext
    let title: String
    @State private var draft: EvidenceImage?
    @State private var problem: String?
    @State private var files = false
    @State private var expanded = false
    @State private var zoom: EvidenceImage?
    @State private var decoded: CGImage?
    #if os(macOS)
    @State private var windowPicker: WindowPicker?
    #else
    @State private var photos = false
    @State private var photo: PhotosPickerItem?
    #endif

    private var preview: EvidenceImage? {
        if let draft { return draft }
        if case let .preview(image) = context.evidenceStatus { return image }
        return nil
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Menu {
                    #if os(macOS)
                    Button("Capture a window…", systemImage: "macwindow") { chooseWindow() }
                    #else
                    Button("Choose a photo…", systemImage: "photo") { photos = true }
                    #endif
                    Button("Choose an image file…", systemImage: "folder") { files = true }
                } label: {
                    Label("Attach evidence", systemImage: "paperclip")
                }
                .fixedSize()
                .disabled(context.evidenceStatus == .busy || draft != nil)
                if !context.evidenceFiles.isEmpty {
                    Button(expanded ? "Hide images" : "View images (\(context.evidenceFiles.count))") { expanded.toggle() }
                        .font(.callout)
                }
            }
            if expanded {
                ForEach(context.evidenceFiles) { file in
                    Button {
                        problem = nil
                        pane.send(.taskEvidence(target, .view(file)))
                    } label: {
                        let label = file.capturedAt == nil ? "Imported" : "Captured"
                        let date = (file.capturedAt ?? file.attachedAt).formatted(date: .abbreviated, time: .shortened)
                        let version = file.version == target.version ? "" : " · earlier version"
                        Label(label + " " + date + version, systemImage: "photo")
                    }
                    .disabled(context.evidenceStatus == .busy || draft != nil)
                }
            }
            if let preview, let image = decoded {
                Button {
                    zoom = preview
                } label: {
                    Image(decorative: image, scale: 1).resizable().scaledToFit().frame(maxHeight: 180)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Inspect image at full size")
                if draft != nil {
                    Text("Attach to “\(title)” in \(target.repository)? Check the image for private information. It stays in Substrate.")
                        .font(.callout)
                }
                HStack {
                    if let draft {
                        Button("Attach image") { pane.send(.taskEvidence(target, .attach(draft))) }
                            .buttonStyle(.borderedProminent)
                    }
                    Button(draft == nil ? "Close" : "Cancel") { clear() }
                }
                .disabled(context.evidenceStatus == .busy)
            }
            if let problem { Text(problem).font(.callout).foregroundStyle(.secondary) }
            switch context.evidenceStatus {
            case .busy: ProgressView().controlSize(.small)
            case .saved: Label("Image attached", systemImage: "checkmark.circle").font(.callout)
            case let .failed(message): Text(message).font(.callout)
            case .preview where decoded == nil: Text("Couldn’t display this image.")
            default: EmptyView()
            }
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
        .onChange(of: preview?.id, initial: true) { _, _ in
            decoded = preview?.png.flatMap(Self.decode)
        }
        .sheet(item: $zoom) { image in
            if let picture = decoded, image.id == preview?.id {
                VStack {
                    ScrollView([.horizontal, .vertical]) {
                        Image(decorative: picture, scale: 1)
                    }
                    Button("Done") { zoom = nil }
                }
                .padding()
                #if os(macOS)
                .frame(minWidth: 440, idealWidth: 820, minHeight: 340, idealHeight: 620)
                #endif
            }
        }
        .fileImporter(isPresented: $files, allowedContentTypes: [.png, .jpeg]) { result in
            guard case let .success(url) = result else { return }
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            guard let size = try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize, size <= EvidenceImage.limit,
                let data = try? Data(contentsOf: url), let image = Self.decode(data)
            else {
                problem = Self.invalid
                return
            }
            prepare(image)
        }
        #if os(iOS)
        .photosPicker(isPresented: $photos, selection: $photo, matching: .images)
        .task(id: photo) {
            guard let photo else { return }
            let data = try? await photo.loadTransferable(type: Data.self)
            guard !Task.isCancelled else { return }
            self.photo = nil
            guard let data, let image = Self.decode(data) else {
                problem = Self.invalid
                return
            }
            prepare(image)
        }
        #endif
        .onChange(of: context.evidenceStatus) { _, status in
            if status == .saved {
                draft = nil
                expanded = true
            }
        }
        .onDisappear {
            #if os(macOS)
            windowPicker?.cancel()
            #endif
            clear()
        }
    }

    private func clear() {
        draft = nil
        decoded = nil
        problem = nil
        pane.send(.clearEvidence(target))
    }

    private static let invalid = "Choose a single image that fits within 12 MB as a PNG."

    static func decode(_ bytes: Data) -> CGImage? {
        guard bytes.count <= EvidenceImage.limit,
            let source = CGImageSourceCreateWithData(bytes as CFData, nil), CGImageSourceGetCount(source) == 1,
            let info = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
            let width = info[kCGImagePropertyPixelWidth] as? Int, let height = info[kCGImagePropertyPixelHeight] as? Int,
            (1 ... 16384).contains(width), (1 ... 16384).contains(height), width * height <= 32_000_000
        else { return nil }
        return CGImageSourceCreateThumbnailAtIndex(
            source, 0,
            [
                kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true,
                kCGImageSourceThumbnailMaxPixelSize: max(width, height),
            ] as CFDictionary)
    }

    private func prepare(_ image: CGImage, capturedAt: Date? = nil) {
        clear()
        draft = Self.selection(image, capturedAt: capturedAt)
        if draft == nil { problem = Self.invalid }
    }

    // Re-encode just the oriented pixels. Do not send paths, EXIF or GPS tags.
    static func selection(_ image: CGImage, capturedAt: Date? = nil) -> EvidenceImage? {
        let bytes = NSMutableData()
        guard let encoder = CGImageDestinationCreateWithData(bytes, UTType.png.identifier as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(encoder, image, nil)
        guard CGImageDestinationFinalize(encoder) else { return nil }
        return EvidenceImage(png: bytes as Data, capturedAt: capturedAt)
    }

    #if os(macOS)
    private func chooseWindow() {
        guard windowPicker == nil else { return }
        let picker = WindowPicker()
        windowPicker = picker
        picker.begin { image, failed in
            windowPicker = nil
            if let image { prepare(image, capturedAt: Date()) }
            if failed { problem = "Couldn’t capture this window. Try again or choose a file." }
        }
    }
    #endif
}

#if os(macOS)
/// The system picker is shared by the process. Refuse a second selection
/// until the first finishes, and release it on cancellation or navigation.
@MainActor
private final class WindowPicker: NSObject, SCContentSharingPickerObserver {
    private var completion: ((CGImage?, Bool) -> Void)?
    private var taking = false
    private let picker = SCContentSharingPicker.shared
    private var previous: SCContentSharingPickerConfiguration?

    func begin(_ completion: @escaping (CGImage?, Bool) -> Void) {
        guard !picker.isActive else {
            completion(nil, true)
            return
        }
        self.completion = completion
        previous = picker.defaultConfiguration
        var config = SCContentSharingPickerConfiguration()
        config.allowedPickerModes = [.singleWindow]
        config.allowsChangingSelectedContent = false
        picker.defaultConfiguration = config
        picker.add(self)
        picker.isActive = true
        picker.present(using: .window)
    }

    func cancel() { finish(nil, failed: false) }

    private func finish(_ image: CGImage?, failed: Bool) {
        guard let callback = completion else { return }
        completion = nil
        picker.remove(self)
        picker.isActive = false
        if let previous { picker.defaultConfiguration = previous }
        callback(image, failed)
    }

    nonisolated func contentSharingPicker(_ picker: SCContentSharingPicker, didCancelFor stream: SCStream?) {
        Task { @MainActor in cancel() }
    }

    nonisolated func contentSharingPickerStartDidFailWithError(_ error: any Error) {
        Task { @MainActor in finish(nil, failed: true) }
    }

    nonisolated func contentSharingPicker(_ picker: SCContentSharingPicker, didUpdateWith filter: SCContentFilter, for stream: SCStream?) {
        Task { @MainActor in
            guard completion != nil, !taking else { return }
            taking = true
            guard filter.style == .window else {
                finish(nil, failed: true)
                return
            }
            let config = SCStreamConfiguration()
            config.showsCursor = false
            let size = filter.contentRect.size
            let scale = CGFloat(filter.pointPixelScale)
            config.width = Int(size.width * scale)
            config.height = Int(size.height * scale)
            guard config.width > 0, config.height > 0, config.width * config.height <= 32_000_000 else {
                finish(nil, failed: true)
                return
            }
            let image = try? await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config)
            finish(image, failed: image == nil)
        }
    }
}
#endif

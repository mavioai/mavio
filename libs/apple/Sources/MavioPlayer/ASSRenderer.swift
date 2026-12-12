import AetherEngine
import CoreGraphics
import Foundation
import Libass
import os

/// Renders ASS subtitles with libass: the script header and the event lines
/// AetherEngine hands over with `preserveASSMarkup`, in the fonts the
/// server lists as the item's attachments, with Core Text for the rest.
public final class ASSRenderer {
    private let library: OpaquePointer
    private let renderer: OpaquePointer
    private let track: UnsafeMutablePointer<ASS_Track>
    private var frameSize = CGSize.zero
    /// The last picture drawn.
    private var last: CGImage?

    /// A renderer of the track the script header describes, with fonts,
    /// font file contents by name, available to it.
    public init?(header: String, fonts: [String: Data] = [:]) {
        guard let library = ass_library_init() else { return nil }
        // Only its errors and warnings are logged.
        ass_set_message_cb(
            library,
            { level, format, args, _ in
                guard level <= 2, let format, let args else { return }
                var buffer = [UInt8](repeating: 0, count: 512)
                let length = buffer.withUnsafeMutableBufferPointer {
                    $0.withMemoryRebound(to: CChar.self) { vsnprintf($0.baseAddress, $0.count, format, args) }
                }
                let message = String(decoding: buffer.prefix(max(0, min(Int(length), buffer.count - 1))), as: UTF8.self)
                Logger(subsystem: "dev.mavio.player", category: "libass").warning("\(message, privacy: .public)")
            }, nil)
        for (name, data) in fonts {
            data.withUnsafeBytes { bytes in
                let base = UnsafeMutableRawPointer(mutating: bytes.baseAddress)?.assumingMemoryBound(to: CChar.self)
                ass_add_font(library, name, base, Int32(bytes.count))
            }
        }
        guard let renderer = ass_renderer_init(library) else {
            ass_library_done(library)
            return nil
        }
        // Core Text finds the fonts the attachments lack.
        ass_set_fonts(renderer, nil, "sans-serif", Int32(ASS_FONTPROVIDER_AUTODETECT.rawValue), nil, 1)
        guard let track = ass_new_track(library) else {
            ass_renderer_done(renderer)
            ass_library_done(library)
            return nil
        }
        var header = Array(header.utf8CString)
        ass_process_codec_private(track, &header, Int32(header.count - 1))
        self.library = library
        self.renderer = renderer
        self.track = track
    }

    deinit {
        ass_free_track(track)
        ass_renderer_done(renderer)
        ass_library_done(library)
    }

    /// Adds an event line (`ReadOrder,Layer,Style,Name,MarginL,MarginR,
    /// MarginV,Effect,Text`) shown from start for duration, in seconds; a
    /// line whose ReadOrder the track has is ignored.
    public func add(event: String, start: TimeInterval, duration: TimeInterval) {
        var line = Array(event.utf8CString)
        ass_process_chunk(track, &line, Int32(line.count - 1), Int64(start * 1000), Int64(duration * 1000))
    }

    /// Adds the event lines of an AetherEngine cue of an ASS track loaded
    /// with `preserveASSMarkup`, one per line of its text.
    public func add(cue: SubtitleCue) {
        guard case let .text(text) = cue.body else { return }
        for line in text.split(separator: "\n") {
            add(event: String(line), start: cue.startTime, duration: cue.endTime - cue.startTime)
        }
    }

    /// Drops every event, as after a seek.
    public func flush() {
        ass_flush_events(track)
    }

    /// Draws the track in a subtitle style (docs/clients.md §6.3.36): as
    /// authored, scaled by its size, or with its dialogue in it, the tags
    /// of the lines and what they position themselves kept.
    public func setStyle(_ style: SubtitleStyle) {
        switch style.assOverride {
        case .keep:
            ass_set_selective_style_override_enabled(renderer, Int32(ASS_OVERRIDE_DEFAULT.rawValue))
            ass_set_font_scale(renderer, 1)
        case .scale:
            ass_set_selective_style_override_enabled(renderer, Int32(ASS_OVERRIDE_DEFAULT.rawValue))
            ass_set_font_scale(renderer, Double(style.size))
        case .force:
            var user = Self.assStyle(
                style,
                playRes: CGSize(
                    width: Int(track.pointee.PlayResX), height: Int(track.pointee.PlayResY)))
            "Mavio".withCString { name in
                Self.fontName(style.font).withCString { font in
                    user.Name = UnsafeMutablePointer(mutating: name)
                    user.FontName = UnsafeMutablePointer(mutating: font)
                    ass_set_selective_style_override(renderer, &user)
                }
            }
            let bits =
                ASS_OVERRIDE_BIT_STYLE.rawValue | ASS_OVERRIDE_BIT_SELECTIVE_FONT_SCALE.rawValue
                | ASS_OVERRIDE_BIT_MARGINS.rawValue
            ass_set_selective_style_override_enabled(renderer, Int32(bits))
            ass_set_font_scale(renderer, 1)
        }
        // Drawn again at the next frame.
        frameSize = .zero
    }

    /// The font libass finds through Core Text for a style's font.
    private static func fontName(_ font: SubtitleStyle.Font) -> String {
        switch font {
        case .system, .sans: "PingFang SC"
        case .serif: "Songti SC"
        case .rounded: "Yuanti SC"
        case .monospace: "Menlo"
        }
    }

    /// A style's dialogue style for libass: sizes in its frame 288 high,
    /// which it scales to the script's, and margins in the script's.
    static func assStyle(_ style: SubtitleStyle, playRes: CGSize) -> ASS_Style {
        let s = style.resolved()
        let size = 288 * SubtitleStyle.sizeFraction * s.size
        let boxed = s.backgroundColor & 0xFF != 0
        let (outline, shadow): (CGFloat, CGFloat) =
            switch s.edge {
            case .none: (0, 0)
            case .shadow: (size * 0.02, size * 0.05)
            case .outline: (size * 0.06, 0)
            case .dropShadow: (0, size * 0.07)
            case .raised, .depressed: (size * 0.025, size * 0.04)
            }
        // libass's colors are 0xRRGGBB and a transparency.
        let color = { (rgba: UInt32) in rgba & 0xFFFF_FF00 | (0xFF - rgba & 0xFF) }
        var user = ASS_Style()
        user.FontSize = Double(size)
        user.PrimaryColour = color(s.textColor)
        user.SecondaryColour = color(s.textColor)
        // A box takes the outline's color, as VSFilter draws it.
        user.OutlineColour = color(boxed ? s.backgroundColor : s.edgeColor)
        user.BackColour = color(s.edgeColor)
        user.Bold = s.bold ? 1 : 0
        user.ScaleX = 1
        user.ScaleY = 1
        user.BorderStyle = boxed ? 3 : 1
        user.Outline = Double(boxed ? size * 0.12 : outline)
        user.Shadow = Double(boxed ? 0 : shadow)
        user.Alignment = 2
        let height = playRes.height > 0 ? playRes.height : 288
        let width = playRes.width > 0 ? playRes.width : height * 4 / 3
        user.MarginL = Int32(width * 0.03)
        user.MarginR = Int32(width * 0.03)
        user.MarginV = Int32(s.bottomMargin * height)
        return user
    }

    /// The subtitles shown at a time, drawn over a transparent picture of a
    /// size, with whether they differ from the last ones drawn; nil when
    /// nothing is shown. Unchanged subtitles are the last picture again.
    public func render(at time: TimeInterval, size: CGSize) -> (image: CGImage?, changed: Bool) {
        let width = Int(size.width), height = Int(size.height)
        guard width > 0, height > 0 else { return (nil, false) }
        let resized = size != frameSize
        if resized {
            frameSize = size
            ass_set_frame_size(renderer, Int32(width), Int32(height))
            ass_set_storage_size(renderer, Int32(width), Int32(height))
        }
        var change: Int32 = 0
        var image = ass_render_frame(renderer, track, Int64(time * 1000), &change)
        guard change != 0 || resized else { return (last, false) }
        guard image != nil else {
            last = nil
            return (nil, true)
        }
        // Premultiplied RGBA, each image's alpha bitmap blended in its color.
        var pixels = [UInt8](repeating: 0, count: width * height * 4)
        while let current = image {
            Self.blend(current.pointee, into: &pixels, width: width, height: height)
            image = current.pointee.next
        }
        let data = CFDataCreate(nil, pixels, pixels.count)!
        last = CGImage(
            width: width, height: height, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: width * 4,
            space: CGColorSpace(name: CGColorSpace.sRGB)!,
            bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue),
            provider: CGDataProvider(data: data)!, decode: nil, shouldInterpolate: false, intent: .defaultIntent)
        return (last, true)
    }

    private static func blend(_ image: ASS_Image, into pixels: inout [UInt8], width: Int, height: Int) {
        // color is 0xRRGGBBAA, AA its transparency.
        let r = Int(image.color >> 24 & 0xFF), g = Int(image.color >> 16 & 0xFF), b = Int(image.color >> 8 & 0xFF)
        let opacity = 255 - Int(image.color & 0xFF)
        guard opacity > 0, let bitmap = image.bitmap else { return }
        for y in 0..<Int(image.h) {
            let row = Int(image.dst_y) + y
            guard row >= 0, row < height else { continue }
            for x in 0..<Int(image.w) {
                let column = Int(image.dst_x) + x
                guard column >= 0, column < width else { continue }
                let a = Int(bitmap[y * Int(image.stride) + x]) * opacity / 255
                guard a > 0 else { continue }
                let i = (row * width + column) * 4
                pixels[i] = UInt8((r * a + Int(pixels[i]) * (255 - a)) / 255)
                pixels[i + 1] = UInt8((g * a + Int(pixels[i + 1]) * (255 - a)) / 255)
                pixels[i + 2] = UInt8((b * a + Int(pixels[i + 2]) * (255 - a)) / 255)
                pixels[i + 3] = UInt8(a + Int(pixels[i + 3]) * (255 - a) / 255)
            }
        }
    }
}

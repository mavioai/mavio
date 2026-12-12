import Foundation
import MavioKit
import MavioPlayer

/// The secondary subtitle of a playback (docs/clients.md §6.5): a text
/// subtitle in another language drawn under the subtitle chosen, picked
/// without starting again, as the web UI's.
public enum SecondarySubtitles {
    /// The text subtitles that can show under the subtitle at primary.
    public static func tracks(_ info: PlaybackInfo, primary: Int32) -> [SubtitleTrack] {
        info.subtitles.filter { $0.textUrl != nil && $0.streamIndex != primary }
    }

    /// Whether the subtitle at primary holds two languages itself, so no
    /// secondary subtitle shows.
    public static func bilingual(_ info: PlaybackInfo, primary: Int32) -> Bool {
        (info.subtitles.first { $0.streamIndex == primary }?.languages.count ?? 0) > 1
    }

    /// The lines of the secondary subtitle at index, read whole; nil for
    /// none, while the subtitle chosen is bilingual itself, or when it
    /// can't be read.
    public static func lines(_ info: PlaybackInfo, index: Int32) async -> (any SecondaryLines)? {
        guard index >= 0, !bilingual(info, primary: info.subtitleStreamIndex ?? -1),
            let url = info.subtitles.first(where: { $0.streamIndex == index })?.textUrl.flatMap(URL.init(string:)),
            let (data, response) = try? await URLSession.shared.data(from: url),
            (response as? HTTPURLResponse).map({ (200..<300).contains($0.statusCode) }) ?? true
        else { return nil }
        return SecondarySubtitle(webvtt: String(decoding: data, as: UTF8.self))
    }
}

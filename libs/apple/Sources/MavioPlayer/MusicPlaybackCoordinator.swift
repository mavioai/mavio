import Foundation
import MediaPlayer

/// Unified Apple Music + Music Video playback coordinator (`docs/music.md` §9.2):
/// manages Song <-> MV mode switching with ±5s cut-matching timestamp handoff,
/// Concert (>15 min) full-player handoff, Living-Room TV MV mode, and
/// CarPlay audio-only safety enforcement (`preferAudioOnly = true`).
@MainActor
public final class MusicPlaybackCoordinator {
    /// Active playback surface in the Music space.
    public enum Surface: String, Sendable, Equatable {
        case audio
        case mv
    }

    /// Maximum duration delta (seconds) between studio audio and MV for
    /// seamless timestamp handoff on Song <-> MV switches.
    public static let cutSyncToleranceSeconds: TimeInterval = 5.0

    /// Threshold (seconds) above which a music video is treated as a full
    /// concert film and routed to Mavio's full Video Player.
    public static let concertThresholdSeconds: TimeInterval = 15 * 60

    public private(set) var surface: Surface = .audio
    /// True while connected to CarPlay (forces `preferAudioOnly = true` and hides video surface).
    public var carPlayConnected: Bool = false

    public init() {}

    /// Computes the target start time when transitioning between Song and MV.
    /// Returns `currentPosition` when durations match within `±5s`, else `0`.
    public static func handoffPosition(
        fromPosition currentPosition: TimeInterval,
        fromDuration: TimeInterval,
        toDuration: TimeInterval
    ) -> TimeInterval {
        guard currentPosition > 0.5, fromDuration > 0, toDuration > 0 else { return 0 }
        guard abs(toDuration - fromDuration) <= cutSyncToleranceSeconds else { return 0 }
        guard currentPosition < toDuration - 1.0 else { return 0 }
        return currentPosition
    }

    /// Reports whether an item should open in Mavio's full Video Player
    /// (HDR/chapters/ASS subtitles) rather than the inline Music MV stage.
    public static func shouldUseFullVideoPlayer(durationSeconds: TimeInterval, videoKind: String) -> Bool {
        videoKind.caseInsensitiveCompare("concert") == .orderedSame
            || durationSeconds >= concertThresholdSeconds
    }

    /// Reports whether MV video resolution must request `prefer_audio_only = true`.
    public var shouldForceAudioOnly: Bool {
        carPlayConnected
    }

    /// Transitions to the requested surface, clamping to `.audio` while CarPlay is active.
    @discardableResult
    public func setSurface(_ requested: Surface) -> Surface {
        let effective: Surface = carPlayConnected ? .audio : requested
        surface = effective
        return effective
    }

    /// Returns the appropriate `MPNowPlayingInfoMediaType` for the active surface.
    public var nowPlayingMediaType: MPNowPlayingInfoMediaType {
        surface == .mv && !carPlayConnected ? .video : .audio
    }
}

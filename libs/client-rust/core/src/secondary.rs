//! The secondary subtitle (`docs/clients.md` §6.1): a text subtitle the
//! server reads as a file, fetched whole as WebVTT from its track's
//! `text_url`, whose cues the players draw under the primary's in the
//! secondary subtitle's size and color, and which libmpv shows as its
//! secondary subtitle from an ASS script in that size and color.

use std::fmt::Write as _;
use std::time::Duration;

use crate::appearance::{SUBTITLE_SIZE_FRACTION, SubtitleAppearance, SubtitleEdge};

/// A cue of a subtitle: when it shows and its text, without tags, a line
/// or more.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TextCue {
    /// When it shows.
    pub start: Duration,
    /// When it hides.
    pub end: Duration,
    /// Its lines, joined with line breaks.
    pub text: String,
}

/// The cues of a secondary subtitle, by start.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SecondaryCues {
    cues: Vec<TextCue>,
}

impl SecondaryCues {
    /// The cues of a WebVTT file; blocks that are not cues, and cues without
    /// text, are left out.
    pub fn parse_webvtt(text: &str) -> Self {
        let text = text.replace("\r\n", "\n").replace('\r', "\n");
        let mut cues = Vec::new();
        for block in text.split("\n\n") {
            let mut lines = block.lines().skip_while(|l| l.trim().is_empty());
            let Some(timing) = lines.by_ref().find(|l| l.contains("-->")) else {
                continue;
            };
            let Some((start, end)) = timing.split_once("-->") else {
                continue;
            };
            let end = end.split_whitespace().next().unwrap_or_default();
            let (Some(start), Some(end)) = (timestamp(start.trim()), timestamp(end)) else {
                continue;
            };
            let body = lines
                .map(plain)
                .map(|l| l.trim().to_owned())
                .filter(|l| !l.is_empty())
                .collect::<Vec<_>>()
                .join("\n");
            if !body.is_empty() && end > start {
                cues.push(TextCue {
                    start,
                    end,
                    text: body,
                });
            }
        }
        cues.sort_by_key(|c| c.start);
        SecondaryCues { cues }
    }

    /// The cues, by start.
    pub fn cues(&self) -> &[TextCue] {
        &self.cues
    }

    /// The text showing at a time, the lines of the cues showing then
    /// joined, with when the soonest of them hides; `None` when none shows.
    pub fn text_at(&self, at: Duration) -> Option<(String, Duration)> {
        // Cues starting after `at` cannot show; those before may overlap it.
        let upto = self.cues.partition_point(|c| c.start <= at);
        let mut text = String::new();
        let mut end = Duration::MAX;
        for c in self.cues[..upto].iter().filter(|c| at < c.end) {
            if !text.is_empty() {
                text.push('\n');
            }
            text.push_str(&c.text);
            end = end.min(c.end);
        }
        (!text.is_empty()).then_some((text, end))
    }

    /// The cues as an ASS script for libmpv's secondary subtitle
    /// (`secondary-sid`, with `secondary-sub-ass-override=no`): each at the
    /// bottom of the picture in the look's secondary size and color, with
    /// its font, bold, edge and background; `font` names the font's face on
    /// the device. Sizes are in pixels of a picture 720 high, as mpv's.
    pub fn mpv_ass(&self, look: &SubtitleAppearance, font: Option<&str>) -> String {
        let size = SUBTITLE_SIZE_FRACTION * look.size * look.original_size * 720.0;
        let boxed = look.background_color & 0xFF != 0;
        let (border, shadow) = if boxed {
            (size * 0.15, 0.0)
        } else {
            match look.edge {
                SubtitleEdge::None => (0.0, 0.0),
                SubtitleEdge::Shadow => (0.0, 2.0),
                SubtitleEdge::Outline => (2.5, 0.0),
                SubtitleEdge::DropShadow => (0.0, 3.0),
                SubtitleEdge::Raised | SubtitleEdge::Depressed => (1.0, 1.5),
            }
        };
        let outline = if boxed {
            look.background_color
        } else {
            look.edge_color
        };
        let mut out = format!(
            "[Script Info]\nScriptType: v4.00+\nPlayResX: 1280\nPlayResY: 720\n\
             ScaledBorderAndShadow: yes\nWrapStyle: 0\n\n[V4+ Styles]\n\
             Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, \
             OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, \
             ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, \
             MarginR, MarginV, Encoding\n\
             Style: Default,{},{size:.1},{},&H000000FF,{},{},{},0,0,0,100,100,0,0,{},\
             {border:.1},{shadow:.1},2,40,40,{:.0},1\n\n[Events]\n\
             Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n",
            font.unwrap_or("sans-serif"),
            ass_color(look.original_color),
            ass_color(outline),
            ass_color(look.edge_color),
            if look.bold { -1 } else { 0 },
            if boxed { 3 } else { 1 },
            look.bottom_margin * 720.0,
        );
        for c in &self.cues {
            // Braces would open override tags, and backslashes escapes.
            let text = c
                .text
                .replace('\\', "\\\u{200b}")
                .replace('{', "(")
                .replace('}', ")")
                .replace('\n', "\\N");
            let _ = writeln!(
                out,
                "Dialogue: 0,{},{},Default,,0,0,0,,{text}",
                ass_time(c.start),
                ass_time(c.end)
            );
        }
        out
    }

    /// The margin of the primary subtitle above the bottom while the
    /// secondary shows under it, in mpv's `sub-margin-y` pixels: the look's
    /// margin and the secondary's lines, two at most.
    pub fn mpv_primary_margin(&self, look: &SubtitleAppearance) -> f32 {
        let lines = self
            .cues
            .iter()
            .map(|c| c.text.lines().count())
            .max()
            .unwrap_or(1)
            .clamp(1, 2) as f32;
        let line = SUBTITLE_SIZE_FRACTION * look.size * look.original_size * 720.0 * 1.25;
        look.bottom_margin * 720.0 + lines * line
    }
}

/// An ASS color, `&HAABBGGRR` with its alpha a transparency, of 0xRRGGBBAA.
fn ass_color(c: u32) -> String {
    let [r, g, b, a] = c.to_be_bytes();
    format!("&H{:02X}{b:02X}{g:02X}{r:02X}", 255 - a)
}

/// An ASS timestamp, `h:mm:ss.cc`.
fn ass_time(d: Duration) -> String {
    let cs = d.as_millis() / 10;
    format!(
        "{}:{:02}:{:02}.{:02}",
        cs / 360_000,
        cs / 6000 % 60,
        cs / 100 % 60,
        cs % 100
    )
}

/// A WebVTT timestamp, `hh:mm:ss.ttt` or `mm:ss.ttt`.
fn timestamp(s: &str) -> Option<Duration> {
    let (clock, millis) = s.split_once(['.', ','])?;
    let millis: u64 = millis.get(..3).unwrap_or(millis).parse().ok()?;
    let parts = clock
        .split(':')
        .map(|p| p.parse::<u64>().ok())
        .collect::<Option<Vec<_>>>()?;
    let secs = match parts.as_slice() {
        [h, m, s] => h * 3600 + m * 60 + s,
        [m, s] => m * 60 + s,
        _ => return None,
    };
    Some(Duration::from_millis(secs * 1000 + millis))
}

/// A cue's line without its tags, its character references decoded.
fn plain(line: &str) -> String {
    let mut out = String::with_capacity(line.len());
    let mut in_tag = false;
    for ch in line.chars() {
        match ch {
            '<' => in_tag = true,
            '>' if in_tag => in_tag = false,
            _ if !in_tag => out.push(ch),
            _ => {}
        }
    }
    out.replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&nbsp;", "\u{a0}")
        .replace("&lrm;", "\u{200e}")
        .replace("&rlm;", "\u{200f}")
        .replace("&amp;", "&")
}

#[cfg(test)]
mod tests {
    use super::*;

    const VTT: &str = "WEBVTT\r\n\r\nNOTE a note\r\n\r\n1\r\n00:00:01.000 --> 00:00:03.500 align:center\r\n<i>Hello</i> &amp; bye\r\nthere\r\n\r\n00:02.000 --> 00:04.000\r\nOverlap\r\n\r\n00:00:05.000 --> 00:00:05.000\r\nEmpty span\r\n";

    #[test]
    fn parses_webvtt() {
        let got = SecondaryCues::parse_webvtt(VTT);
        let want = vec![
            TextCue {
                start: Duration::from_secs(1),
                end: Duration::from_millis(3500),
                text: "Hello & bye\nthere".into(),
            },
            TextCue {
                start: Duration::from_secs(2),
                end: Duration::from_secs(4),
                text: "Overlap".into(),
            },
        ];
        assert_eq!(
            got.cues(),
            want.as_slice(),
            "got = {got:?}, want = {want:?}"
        );
    }

    #[test]
    fn text_at_joins_the_cues_showing() {
        let c = SecondaryCues::parse_webvtt(VTT);
        let cases = [
            (Duration::from_millis(500), None),
            (
                Duration::from_millis(1500),
                Some(("Hello & bye\nthere".to_owned(), Duration::from_millis(3500))),
            ),
            (
                Duration::from_millis(2500),
                Some((
                    "Hello & bye\nthere\nOverlap".to_owned(),
                    Duration::from_millis(3500),
                )),
            ),
            (
                Duration::from_millis(3500),
                Some(("Overlap".to_owned(), Duration::from_secs(4))),
            ),
            (Duration::from_secs(4), None),
        ];
        for (at, want) in cases {
            let got = c.text_at(at);
            assert_eq!(got, want, "text_at({at:?}): got = {got:?}, want = {want:?}");
        }
    }

    #[test]
    fn mpv_ass_draws_in_the_secondary_look() {
        let c =
            SecondaryCues::parse_webvtt("WEBVTT\n\n01:02:03.004 --> 01:02:04.000\n{a} \\N\nb\n");
        let look = SubtitleAppearance {
            size: 1.0,
            original_size: 0.75,
            original_color: 0x11_22_33_CC,
            bottom_margin: 0.05,
            edge: SubtitleEdge::Outline,
            edge_color: 0x00_00_00_FF,
            background_color: 0,
            bold: false,
            ..SubtitleAppearance::default()
        };
        let got = c.mpv_ass(&look, Some("Noto Sans"));
        for want in [
            "Style: Default,Noto Sans,30.0,&H33332211,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,2.5,0.0,2,40,40,36,1\n",
            "Dialogue: 0,1:02:03.00,1:02:04.00,Default,,0,0,0,,(a) \\\u{200b}N\\Nb\n",
        ] {
            assert!(got.contains(want), "got = {got}, want a line {want}");
        }
        let margin = c.mpv_primary_margin(&look);
        assert!((margin - 111.0).abs() < 0.01, "got = {margin}, want = 111");
    }
}

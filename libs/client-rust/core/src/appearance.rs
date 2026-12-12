//! How subtitles look on the user's devices (`docs/clients.md` §6.3.36):
//! the account's choice, its presets, and the options of mpv, which the
//! clients' libmpv players take.

use mavio_api::proto::mavio::user::v1::{
    AssOverride as AssOverrideProto, DeviceKind as DeviceKindProto,
    SubtitleAppearance as SubtitleAppearanceProto, SubtitleEdge as SubtitleEdgeProto,
    SubtitleFont as SubtitleFontProto,
};

/// A kind of device, which subtitles look alike on.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum DeviceKind {
    /// Phones, and the web UI on a narrow touch screen.
    Phone,
    /// Tablets, and the web UI on a wider touch screen.
    Tablet,
    /// Computers: the Mac and desktop apps, the web UI elsewhere.
    Computer,
    /// Televisions, television mode on a computer included.
    Tv,
}

impl DeviceKind {
    /// The kinds, smallest screen first.
    pub const ALL: [DeviceKind; 4] = [
        DeviceKind::Phone,
        DeviceKind::Tablet,
        DeviceKind::Computer,
        DeviceKind::Tv,
    ];

    pub(crate) fn from_proto(k: Option<DeviceKindProto>) -> Option<Self> {
        match k? {
            DeviceKindProto::DEVICE_KIND_PHONE => Some(DeviceKind::Phone),
            DeviceKindProto::DEVICE_KIND_TABLET => Some(DeviceKind::Tablet),
            DeviceKindProto::DEVICE_KIND_COMPUTER => Some(DeviceKind::Computer),
            DeviceKindProto::DEVICE_KIND_TV => Some(DeviceKind::Tv),
            _ => None,
        }
    }

    pub(crate) fn to_proto(self) -> DeviceKindProto {
        match self {
            DeviceKind::Phone => DeviceKindProto::DEVICE_KIND_PHONE,
            DeviceKind::Tablet => DeviceKindProto::DEVICE_KIND_TABLET,
            DeviceKind::Computer => DeviceKindProto::DEVICE_KIND_COMPUTER,
            DeviceKind::Tv => DeviceKindProto::DEVICE_KIND_TV,
        }
    }
}

/// The family subtitles are drawn in.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum SubtitleFont {
    /// The platform's interface font.
    #[default]
    System,
    /// A sans serif face.
    Sans,
    /// A serif face.
    Serif,
    /// A rounded face.
    Rounded,
    /// A monospace face.
    Monospace,
}

/// What sets subtitles' letters off from the picture.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum SubtitleEdge {
    /// A soft shadow.
    #[default]
    Shadow,
    /// Nothing.
    None,
    /// An outline around the letters.
    Outline,
    /// A hard shadow down and to the right.
    DropShadow,
    /// Letters raised, lit from above.
    Raised,
    /// Letters pressed in, lit from below.
    Depressed,
}

/// How much of an SSA or ASS subtitle's styling gives way to the user's.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum AssOverride {
    /// Drawn as styled.
    #[default]
    Keep,
    /// Scaled by the size, its styling kept.
    Scale,
    /// Its styles replaced by the user's; what its events set in their own
    /// tags (placement, motion, drawings, colors and sizes) stays.
    Force,
}

/// A look of the presets the settings offer.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SubtitlePreset {
    /// White with a soft shadow.
    Standard,
    /// Larger, outlined.
    Large,
    /// Yellow, outlined in black.
    HighContrast,
    /// White on a dark box.
    Boxed,
}

/// How subtitles look. Sizes are shares: `size` of the default size, a
/// picture's height over 18; `original_size`, the secondary subtitle's, of the primary's;
/// `bottom_margin` of the picture's height. Colors are 0xRRGGBBAA.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct SubtitleAppearance {
    /// The device's caption style for the font, colors, edge and
    /// background, its size scaling `size`, where the device has one.
    pub follow_system: bool,
    /// The size, a share of the default.
    pub size: f32,
    /// The family.
    pub font: SubtitleFont,
    /// Whether letters are bold.
    pub bold: bool,
    /// The letters' color.
    pub text_color: u32,
    /// What sets the letters off.
    pub edge: SubtitleEdge,
    /// The edge's color.
    pub edge_color: u32,
    /// The color of the box behind the lines; transparent for none.
    pub background_color: u32,
    /// How far above the picture's bottom the last line ends, a share of
    /// its height.
    pub bottom_margin: f32,
    /// The size of the secondary subtitle, shown under the primary.
    pub original_size: f32,
    /// The color of the secondary subtitle.
    pub original_color: u32,
    /// How much of an SSA or ASS subtitle's styling gives way.
    pub ass_override: AssOverride,
}

impl Default for SubtitleAppearance {
    /// The appearance the kinds' defaults start from: the device's caption
    /// style, white text with a soft shadow otherwise.
    fn default() -> Self {
        SubtitleAppearance {
            follow_system: true,
            size: 1.0,
            font: SubtitleFont::System,
            bold: false,
            text_color: 0xFFFF_FFFF,
            edge: SubtitleEdge::Shadow,
            edge_color: 0x0000_00FF,
            background_color: 0x0000_0000,
            bottom_margin: 0.06,
            original_size: 0.75,
            original_color: 0xFFFF_FFB8,
            ass_override: AssOverride::Keep,
        }
    }
}

impl SubtitleAppearance {
    /// The appearance of a kind of device the user chose none for, as the
    /// server's (`core.DefaultSubtitleAppearance`): larger text on a phone
    /// held close, smaller on a computer's screen, and on a television's
    /// the lines higher, inside the title-safe area, and outlined.
    pub fn default_for(kind: DeviceKind) -> Self {
        let d = SubtitleAppearance::default();
        match kind {
            DeviceKind::Phone => SubtitleAppearance {
                size: 1.15,
                bottom_margin: 0.05,
                original_size: 0.8,
                ..d
            },
            DeviceKind::Tablet => SubtitleAppearance { size: 1.05, ..d },
            DeviceKind::Computer => SubtitleAppearance {
                size: 0.9,
                bottom_margin: 0.07,
                original_size: 0.7,
                ..d
            },
            DeviceKind::Tv => SubtitleAppearance {
                bottom_margin: 0.08,
                edge: SubtitleEdge::Outline,
                original_color: 0xFFFF_FFCC,
                ..d
            },
        }
    }
}

/// The share of a picture's height the default size of subtitles is.
pub const SUBTITLE_SIZE_FRACTION: f32 = 1.0 / 18.0;

impl SubtitleAppearance {
    /// This appearance with a preset's look: its font, colors, edge and
    /// background, and size; its own choice of the system's style, margin
    /// and ASS override kept.
    pub fn with_preset(&self, preset: SubtitlePreset) -> Self {
        let base = SubtitleAppearance {
            follow_system: false,
            ..SubtitleAppearance::default()
        };
        let look = match preset {
            SubtitlePreset::Standard => base,
            SubtitlePreset::Large => SubtitleAppearance {
                size: 1.35,
                edge: SubtitleEdge::Outline,
                ..base
            },
            SubtitlePreset::HighContrast => SubtitleAppearance {
                text_color: 0xFFE6_00FF,
                bold: true,
                edge: SubtitleEdge::Outline,
                original_color: 0xFFF5_99E6,
                ..base
            },
            SubtitlePreset::Boxed => SubtitleAppearance {
                edge: SubtitleEdge::None,
                background_color: 0x0000_00B3,
                ..base
            },
        };
        SubtitleAppearance {
            follow_system: false,
            bottom_margin: self.bottom_margin,
            ass_override: self.ass_override,
            ..look
        }
    }

    /// The preset this appearance's look is, if any.
    pub fn preset(&self) -> Option<SubtitlePreset> {
        [
            SubtitlePreset::Standard,
            SubtitlePreset::Large,
            SubtitlePreset::HighContrast,
            SubtitlePreset::Boxed,
        ]
        .into_iter()
        .find(|p| !self.follow_system && self.with_preset(*p) == *self)
    }

    /// The options of mpv that draw subtitles so, for a picture `height`
    /// pixels high; `font` names the family's face on the device, when it
    /// has one. mpv sizes in pixels of a picture 720 high, scaled to the
    /// picture's.
    pub fn mpv_options(&self, font: Option<&str>) -> Vec<(String, String)> {
        let px = |share: f32| format!("{:.1}", share * 720.0);
        let mut o = vec![
            (
                "sub-font-size".into(),
                px(SUBTITLE_SIZE_FRACTION * self.size),
            ),
            ("sub-margin-y".into(), px(self.bottom_margin)),
            ("sub-bold".into(), yes(self.bold)),
            ("sub-color".into(), mpv_color(self.text_color)),
            ("sub-back-color".into(), mpv_color(self.background_color)),
            ("sub-scale".into(), "1".into()),
        ];
        let boxed = self.background_color & 0xFF != 0;
        o.push((
            "sub-border-style".into(),
            if boxed {
                "background-box"
            } else {
                "outline-and-shadow"
            }
            .into(),
        ));
        let (border, shadow) = match self.edge {
            SubtitleEdge::None => (0.0, 0.0),
            SubtitleEdge::Shadow => (0.0, 2.0),
            SubtitleEdge::Outline => (2.5, 0.0),
            SubtitleEdge::DropShadow => (0.0, 3.0),
            SubtitleEdge::Raised | SubtitleEdge::Depressed => (1.0, 1.5),
        };
        o.push(("sub-outline-size".into(), format!("{border:.1}")));
        o.push(("sub-outline-color".into(), mpv_color(self.edge_color)));
        o.push(("sub-shadow-offset".into(), format!("{shadow:.1}")));
        o.push(("sub-shadow-color".into(), mpv_color(self.edge_color)));
        if let Some(f) = font {
            o.push(("sub-font".into(), f.into()));
        }
        let (ass, scale) = match self.ass_override {
            AssOverride::Keep => ("yes", 1.0),
            AssOverride::Scale => ("scale", self.size),
            AssOverride::Force => ("force", 1.0),
        };
        o.push(("sub-ass-override".into(), ass.into()));
        if scale != 1.0 {
            o.retain(|(k, _)| k != "sub-scale");
            o.push(("sub-scale".into(), format!("{scale:.2}")));
            // sub-scale scales text subtitles too, whose size is set.
            if let Some((_, v)) = o.iter_mut().find(|(k, _)| k == "sub-font-size") {
                *v = px(SUBTITLE_SIZE_FRACTION);
            }
        }
        o
    }

    pub(crate) fn from_proto(p: &SubtitleAppearanceProto) -> Self {
        let d = SubtitleAppearance::default();
        SubtitleAppearance {
            follow_system: p.follow_system.unwrap_or(d.follow_system),
            size: p.size.unwrap_or(d.size),
            font: match p.font.and_then(|f| f.as_known()) {
                Some(SubtitleFontProto::SUBTITLE_FONT_SANS) => SubtitleFont::Sans,
                Some(SubtitleFontProto::SUBTITLE_FONT_SERIF) => SubtitleFont::Serif,
                Some(SubtitleFontProto::SUBTITLE_FONT_ROUNDED) => SubtitleFont::Rounded,
                Some(SubtitleFontProto::SUBTITLE_FONT_MONOSPACE) => SubtitleFont::Monospace,
                _ => SubtitleFont::System,
            },
            bold: p.bold.unwrap_or(d.bold),
            text_color: parse_color(p.text_color.as_deref()).unwrap_or(d.text_color),
            edge: match p.edge.and_then(|e| e.as_known()) {
                Some(SubtitleEdgeProto::SUBTITLE_EDGE_NONE) => SubtitleEdge::None,
                Some(SubtitleEdgeProto::SUBTITLE_EDGE_OUTLINE) => SubtitleEdge::Outline,
                Some(SubtitleEdgeProto::SUBTITLE_EDGE_DROP_SHADOW) => SubtitleEdge::DropShadow,
                Some(SubtitleEdgeProto::SUBTITLE_EDGE_RAISED) => SubtitleEdge::Raised,
                Some(SubtitleEdgeProto::SUBTITLE_EDGE_DEPRESSED) => SubtitleEdge::Depressed,
                _ => SubtitleEdge::Shadow,
            },
            edge_color: parse_color(p.edge_color.as_deref()).unwrap_or(d.edge_color),
            background_color: parse_color(p.background_color.as_deref())
                .unwrap_or(d.background_color),
            bottom_margin: p.bottom_margin.unwrap_or(d.bottom_margin),
            original_size: p.original_size.unwrap_or(d.original_size),
            original_color: parse_color(p.original_color.as_deref()).unwrap_or(d.original_color),
            ass_override: match p.ass_override.and_then(|a| a.as_known()) {
                Some(AssOverrideProto::ASS_OVERRIDE_SCALE) => AssOverride::Scale,
                Some(AssOverrideProto::ASS_OVERRIDE_FORCE) => AssOverride::Force,
                _ => AssOverride::Keep,
            },
        }
    }

    pub(crate) fn to_proto(self) -> SubtitleAppearanceProto {
        SubtitleAppearanceProto {
            follow_system: Some(self.follow_system),
            size: Some(self.size),
            font: Some(
                match self.font {
                    SubtitleFont::System => SubtitleFontProto::SUBTITLE_FONT_UNSPECIFIED,
                    SubtitleFont::Sans => SubtitleFontProto::SUBTITLE_FONT_SANS,
                    SubtitleFont::Serif => SubtitleFontProto::SUBTITLE_FONT_SERIF,
                    SubtitleFont::Rounded => SubtitleFontProto::SUBTITLE_FONT_ROUNDED,
                    SubtitleFont::Monospace => SubtitleFontProto::SUBTITLE_FONT_MONOSPACE,
                }
                .into(),
            ),
            bold: Some(self.bold),
            text_color: Some(format_color(self.text_color)),
            edge: Some(
                match self.edge {
                    SubtitleEdge::Shadow => SubtitleEdgeProto::SUBTITLE_EDGE_UNSPECIFIED,
                    SubtitleEdge::None => SubtitleEdgeProto::SUBTITLE_EDGE_NONE,
                    SubtitleEdge::Outline => SubtitleEdgeProto::SUBTITLE_EDGE_OUTLINE,
                    SubtitleEdge::DropShadow => SubtitleEdgeProto::SUBTITLE_EDGE_DROP_SHADOW,
                    SubtitleEdge::Raised => SubtitleEdgeProto::SUBTITLE_EDGE_RAISED,
                    SubtitleEdge::Depressed => SubtitleEdgeProto::SUBTITLE_EDGE_DEPRESSED,
                }
                .into(),
            ),
            edge_color: Some(format_color(self.edge_color)),
            background_color: Some(format_color(self.background_color)),
            bottom_margin: Some(self.bottom_margin),
            original_size: Some(self.original_size),
            original_color: Some(format_color(self.original_color)),
            ass_override: Some(
                match self.ass_override {
                    AssOverride::Keep => AssOverrideProto::ASS_OVERRIDE_UNSPECIFIED,
                    AssOverride::Scale => AssOverrideProto::ASS_OVERRIDE_SCALE,
                    AssOverride::Force => AssOverrideProto::ASS_OVERRIDE_FORCE,
                }
                .into(),
            ),
            ..Default::default()
        }
    }
}

/// 0xRRGGBBAA from "#RRGGBBAA".
fn parse_color(c: Option<&str>) -> Option<u32> {
    let hex = c?.strip_prefix('#')?;
    (hex.len() == 8).then(|| u32::from_str_radix(hex, 16).ok())?
}

/// "#RRGGBBAA" from 0xRRGGBBAA.
fn format_color(c: u32) -> String {
    format!("#{c:08X}")
}

/// mpv's "#AARRGGBB" from 0xRRGGBBAA.
fn mpv_color(c: u32) -> String {
    format!("#{:02X}{:06X}", c & 0xFF, c >> 8)
}

fn yes(b: bool) -> String {
    if b { "yes" } else { "no" }.into()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn kinds_default_as_the_server() {
        let got: Vec<_> = DeviceKind::ALL
            .iter()
            .map(|&k| {
                let a = SubtitleAppearance::default_for(k);
                (k, a.size, a.bottom_margin, a.edge, a.original_size)
            })
            .collect();
        let want = [
            (DeviceKind::Phone, 1.15, 0.05, SubtitleEdge::Shadow, 0.8),
            (DeviceKind::Tablet, 1.05, 0.06, SubtitleEdge::Shadow, 0.75),
            (DeviceKind::Computer, 0.9, 0.07, SubtitleEdge::Shadow, 0.7),
            (DeviceKind::Tv, 1.0, 0.08, SubtitleEdge::Outline, 0.75),
        ];
        assert_eq!(got, want, "got = {got:?}, want = {want:?}");
        for k in DeviceKind::ALL {
            assert_eq!(DeviceKind::from_proto(Some(k.to_proto())), Some(k));
        }
    }

    #[test]
    fn proto_round_trip() {
        let a = SubtitleAppearance {
            follow_system: false,
            size: 1.25,
            font: SubtitleFont::Rounded,
            text_color: 0xFFE6_00FF,
            edge: SubtitleEdge::Outline,
            ass_override: AssOverride::Force,
            ..SubtitleAppearance::default()
        };
        assert_eq!(SubtitleAppearance::from_proto(&a.to_proto()), a);
        assert_eq!(a.to_proto().text_color.as_deref(), Some("#FFE600FF"));
        assert_eq!(
            SubtitleAppearance::from_proto(&SubtitleAppearanceProto::default()),
            SubtitleAppearance::default()
        );
    }

    #[test]
    fn presets() {
        let mine = SubtitleAppearance {
            bottom_margin: 0.1,
            ass_override: AssOverride::Scale,
            ..SubtitleAppearance::default()
        };
        assert_eq!(mine.preset(), None, "following the system");
        let boxed = mine.with_preset(SubtitlePreset::Boxed);
        assert_eq!(boxed.preset(), Some(SubtitlePreset::Boxed));
        assert_eq!(
            (boxed.bottom_margin, boxed.ass_override),
            (0.1, AssOverride::Scale)
        );
        let changed = SubtitleAppearance { size: 1.1, ..boxed };
        assert_eq!(changed.preset(), None);
    }

    #[test]
    fn mpv() {
        let get = |o: &[(String, String)], k: &str| {
            o.iter()
                .find(|(n, _)| n == k)
                .map(|(_, v)| v.clone())
                .unwrap()
        };
        let a = SubtitleAppearance::default().with_preset(SubtitlePreset::Boxed);
        let o = a.mpv_options(Some("Noto Sans"));
        assert_eq!(get(&o, "sub-font-size"), "40.0");
        assert_eq!(get(&o, "sub-color"), "#FFFFFFFF");
        assert_eq!(get(&o, "sub-back-color"), "#B3000000");
        assert_eq!(get(&o, "sub-border-style"), "background-box");
        assert_eq!(get(&o, "sub-font"), "Noto Sans");
        assert_eq!(get(&o, "sub-ass-override"), "yes");
        let scaled = SubtitleAppearance {
            size: 1.5,
            ass_override: AssOverride::Scale,
            ..a
        };
        let o = scaled.mpv_options(None);
        assert_eq!(get(&o, "sub-scale"), "1.50");
        assert_eq!(get(&o, "sub-font-size"), "40.0");
        assert_eq!(get(&o, "sub-ass-override"), "scale");
    }
}

package release

import (
	"fmt"
	"strings"

	"github.com/dlclark/regexp2"
)

// chineseReleaseGroups are the release groups of Chinese private trackers
// and fansub groups, by site, ported from MoviePilot's ReleaseGroupsMatcher
// (app/domain/meta/releasegroup.py, docs/chinese.md §3.4).
var chineseReleaseGroups = [][]string{
	{`FF(?:(?:A|WE)B|CD|E(?:DU|B)|TV)`},            // 0ff
	{`Audies`, `AD(?:Audio|E(?:book|)|Music|Web)`}, // audiences
	{`BeiTai`},                         // beitai
	{`Bts(?:CHOOL|HD|PAD|TV)`, `Zone`}, // btschool
	{`CarPT`},                          // carpt
	{`CHD(?:Bits|PAD|(?:|HK)TV|WEB|)`, `StBOX`, `OneHD`, `Lee`, `xiaopie`}, // chdbits
	{`(?:(?:iNT|(?:HALFC|Mini(?:S|H|FH)D))-|)TLF`},                         // eastgame
	{`(?:DG|GBWE)B`},                             // gainbound
	{`Hares(?:(?:M|T)V|Web|)`},                   // hares
	{`HDA(?:pad|rea|TV)`, `EPiC`},                // hdarea
	{`HDC(?:hina|TV|)`, `k9611`, `tudou`, `iHD`}, // hdchina
	{`D(?:ream|BTV)`, `(?:HD|QHstudI)o`},         // hddolby
	{`beAst(?:TV|)`},                             // hdfans
	{`HDH(?:ome|Pad|TV|WEB|)`},                   // hdhome
	{`HDPT(?:Web|)`},                             // hdpt
	{`HDS(?:ky|TV|Pad|WEB|)`, `AQLJ`},            // hdsky
	{`HDZ(?:one|)`},                              // hdzone
	{`HHWEB`},                                    // hhanclub
	{`HTPT`},                                     // htpt
	{`FRDS`, `Yumi`, `cXcY`},                     // keepfrds
	{`L(?:eague(?:(?:C|H)D|(?:M|T)V|NF|WEB)|HD)`, `i18n`, `CiNT`},     // lemonhd
	{`MTeam(?:TV|)`, `MPAD`, `MWeb`},                                  // mteam
	{`Our(?:Bits|TV)`, `FLTTH`, `Ao`, `PbK`, `MGs`, `iLove(?:HD|TV)`}, // ourbits
	{`Panda`, `AilMWeb`},                     // panda
	{`PiGo(?:NF|(?:H|WE)B)`},                 // piggo
	{`PTer(?:DIY|Game|(?:M|T)V|WEB|)`},       // pterclub
	{`PTH(?:Audio|eBook|music|ome|tv|WEB|)`}, // pthome
	{`PTsbao`, `OPS`, `F(?:Fans(?:AIeNcE|BD|D(?:VD|IY)|TV|WEB)|HDMv)`, `SGXT`}, // ptsbao
	{`PuTao`},                   // putao
	{`CMCT(?:V|)`},              // springsunday
	{`Shark(?:WEB|DIY|TV|MV|)`}, // sharkpt
	{`TJUPT`},                   // tjupt
	{`TTG`, `WiKi`, `NGB`, `DoA`, `(?:ARi|ExRE)N`}, // totheglory
	{
		`B(?:MDru|eyondHD|TN)`, `C(?:fandora|trlhd|MRG)`, `DON`, `EVO`, `FLUX`, `HONE(?:yG|)`,
		`N(?:oGroup|T(?:b|G))`, `PandaMoon`, `SMURF`, `T(?:EPES|aengoo|rollHD )`,
	}, // others
	{
		`ANi`, `HYSUB`, `KTXP`, `LoliHouse`, `MCE`, `Nekomoe kissaten`, `SweetSub`, `MingY`,
		`(?:Lilith|NC)-Raws`, `织梦字幕组`, `枫叶字幕组`, `猎户手抄部`, `喵萌奶茶屋`, `漫猫字幕社`,
		`霜庭云花Sub`, `北宇治字幕组`, `氢气烤肉架`, `云歌字幕组`, `萌樱字幕组`, `极影字幕社`,
		`悠哈璃羽字幕社`, `❀拨雪寻春❀`, `沸羊羊(?:制作|字幕组)`, `(?:桜|樱)都字幕组`,
	}, // anime
	{`FROG(?:E|Web|)`},   // forge
	{`UB(?:its|WEB|TV)`}, // ubits
}

// ReleaseGroupTable finds the release groups of Chinese sites in a name, as
// MoviePilot does: a pattern of the table preceded by "-", "@", "[", "【",
// "&" or "￡" and followed by the end, "@", ".", a space, a bracket or "&".
type ReleaseGroupTable struct {
	re *regexp2.Regexp
}

// NewReleaseGroupTable returns the table of MoviePilot's groups with the
// administrators' patterns added. A pattern that does not compile is an
// error.
func NewReleaseGroupTable(extra []string) (*ReleaseGroupTable, error) {
	var all []string
	for _, site := range chineseReleaseGroups {
		all = append(all, site...)
	}
	for _, p := range extra {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if _, err := regexp2.Compile(p, regexp2.None); err != nil {
			return nil, fmt.Errorf("release group %q: %w", p, err)
		}
		all = append(all, p)
	}
	re, err := regexp2.Compile(`(?<=[-@\[￡【&])(?:`+strings.Join(all, "|")+`)(?=$|[@.\s\]\[】&])`, regexp2.IgnoreCase)
	if err != nil {
		return nil, fmt.Errorf("release groups: %w", err)
	}
	re.MatchTimeout = matchTimeout
	return &ReleaseGroupTable{re: re}, nil
}

// defaultGroupTable is MoviePilot's table alone; it is immutable.
var defaultGroupTable = func() *ReleaseGroupTable {
	t, err := NewReleaseGroupTable(nil)
	if err != nil {
		panic(err)
	}
	return t
}()

// DefaultReleaseGroupTable returns MoviePilot's table without additions.
func DefaultReleaseGroupTable() *ReleaseGroupTable { return defaultGroupTable }

// Match returns the groups of the table found in title, in order, without
// repeats.
func (t *ReleaseGroupTable) Match(title string) []string {
	var out []string
	m, err := t.re.FindStringMatch(title + " ")
	for err == nil && m != nil {
		if g := m.String(); !containsFoldAny(out, g) {
			out = append(out, g)
		}
		m, err = t.re.FindNextMatch(m)
	}
	return out
}

func containsFoldAny(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

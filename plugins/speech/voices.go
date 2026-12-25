// The voices Kokoro and Piper offer: Kokoro's ordered by language, and
// Piper's with the approximate MB of their models.

package main

import (
	"fmt"
	"strings"
)

var kokoroVoices = []string{
	"af_alloy",
	"af_aoede",
	"af_bella",
	"af_heart",
	"af_jessica",
	"af_kore",
	"af_nicole",
	"af_nova",
	"af_river",
	"af_sarah",
	"af_sky",
	"am_adam",
	"am_echo",
	"am_eric",
	"am_fenrir",
	"am_liam",
	"am_michael",
	"am_onyx",
	"am_puck",
	"am_santa",
	"bf_alice",
	"bf_emma",
	"bf_isabella",
	"bf_lily",
	"bm_daniel",
	"bm_fable",
	"bm_george",
	"bm_lewis",
	"ef_dora",
	"em_alex",
	"em_santa",
	"jf_alpha",
	"jf_gongitsune",
	"jf_nezumi",
	"jf_tebukuro",
	"jm_kumo",
	"ff_siwis",
	"hf_alpha",
	"hf_beta",
	"hm_omega",
	"hm_psi",
	"if_sara",
	"im_nicola",
	"pf_dora",
	"pm_alex",
	"pm_santa",
	"zf_xiaobei",
	"zf_xiaoni",
	"zf_xiaoxiao",
	"zf_xiaoyi",
	"zm_yunjian",
	"zm_yunxi",
	"zm_yunxia",
	"zm_yunyang",
}

type piperVoiceEntry struct {
	name string
	mb   int
}

var piperVoices = []piperVoiceEntry{
	{"ar_JO-kareem-low", 60},
	{"ar_JO-kareem-medium", 60},
	{"bg_BG-dimitar-medium", 60},
	{"bn_BD-google-medium", 73},
	{"ca_ES-upc_ona-medium", 60},
	{"ca_ES-upc_ona-x_low", 20},
	{"ca_ES-upc_pau-x_low", 27},
	{"cs_CZ-jirka-low", 60},
	{"cs_CZ-jirka-medium", 60},
	{"cs_CZ-kasandra-medium", 61},
	{"cy_GB-bu_tts-medium", 73},
	{"cy_GB-gwryw_gogleddol-medium", 61},
	{"da_DK-talesyntese-medium", 60},
	{"de_DE-eva_k-x_low", 20},
	{"de_DE-karlsson-low", 60},
	{"de_DE-kerstin-low", 60},
	{"de_DE-mls-medium", 73},
	{"de_DE-pavoque-low", 60},
	{"de_DE-ramona-low", 60},
	{"de_DE-thorsten-high", 109},
	{"de_DE-thorsten-low", 60},
	{"de_DE-thorsten-medium", 60},
	{"de_DE-thorsten_emotional-medium", 73},
	{"el_GR-joy-medium", 61},
	{"el_GR-rapunzelina-low", 60},
	{"el_GR-rapunzelina-medium", 60},
	{"en_GB-alan-low", 60},
	{"en_GB-alan-medium", 60},
	{"en_GB-alba-medium", 60},
	{"en_GB-aru-medium", 73},
	{"en_GB-cori-high", 109},
	{"en_GB-cori-medium", 61},
	{"en_GB-jenny_dioco-medium", 60},
	{"en_GB-northern_english_male-medium", 60},
	{"en_GB-semaine-medium", 73},
	{"en_GB-southern_english_female-low", 60},
	{"en_GB-vctk-medium", 73},
	{"en_US-amy-low", 60},
	{"en_US-amy-medium", 60},
	{"en_US-arctic-medium", 73},
	{"en_US-bryce-medium", 61},
	{"en_US-danny-low", 60},
	{"en_US-hfc_female-medium", 60},
	{"en_US-hfc_male-medium", 60},
	{"en_US-joe-medium", 60},
	{"en_US-john-medium", 61},
	{"en_US-kathleen-low", 60},
	{"en_US-kristin-medium", 61},
	{"en_US-kusal-medium", 60},
	{"en_US-l2arctic-medium", 73},
	{"en_US-lessac-high", 109},
	{"en_US-lessac-low", 60},
	{"en_US-lessac-medium", 60},
	{"en_US-libritts-high", 130},
	{"en_US-libritts_r-medium", 75},
	{"en_US-ljspeech-high", 109},
	{"en_US-ljspeech-medium", 61},
	{"en_US-mike-medium", 60},
	{"en_US-norman-medium", 61},
	{"en_US-reza_ibrahim-medium", 61},
	{"en_US-ryan-high", 115},
	{"en_US-ryan-low", 60},
	{"en_US-ryan-medium", 60},
	{"en_US-sam-medium", 60},
	{"es_AR-daniela-high", 109},
	{"es_ES-carlfm-x_low", 27},
	{"es_ES-davefx-medium", 60},
	{"es_ES-mls_10246-low", 60},
	{"es_ES-mls_9972-low", 60},
	{"es_ES-sharvard-medium", 73},
	{"es_MX-ald-medium", 60},
	{"es_MX-ald-x_low", 20},
	{"es_MX-claude-high", 60},
	{"et_EE-news-medium", 73},
	{"eu_ES-antton-medium", 61},
	{"eu_ES-maider-medium", 61},
	{"fa_IR-amir-medium", 61},
	{"fa_IR-ganji-medium", 61},
	{"fa_IR-ganji_adabi-medium", 61},
	{"fa_IR-gyro-medium", 60},
	{"fa_IR-reza_ibrahim-medium", 61},
	{"fi_FI-harri-low", 67},
	{"fi_FI-harri-medium", 60},
	{"fr_FR-gilles-low", 60},
	{"fr_FR-mls-medium", 73},
	{"fr_FR-mls_1840-low", 60},
	{"fr_FR-siwis-low", 27},
	{"fr_FR-siwis-medium", 60},
	{"fr_FR-tom-medium", 61},
	{"fr_FR-upmc-medium", 73},
	{"he_IL-saspeech-medium", 60},
	{"hi_IN-pratham-medium", 61},
	{"hi_IN-priyamvada-medium", 61},
	{"hi_IN-rohan-medium", 60},
	{"hu_HU-anna-medium", 60},
	{"hu_HU-berta-medium", 60},
	{"hu_HU-imre-medium", 60},
	{"hy_AM-gor-medium", 61},
	{"id_ID-news_tts-medium", 60},
	{"is_IS-bui-medium", 73},
	{"is_IS-salka-medium", 73},
	{"is_IS-steinn-medium", 73},
	{"is_IS-ugla-medium", 73},
	{"it_IT-paola-medium", 61},
	{"it_IT-riccardo-x_low", 27},
	{"it_IT-serena-high", 109},
	{"it_IT-serena-medium", 61},
	{"ja_JP-hi_fi_captain-medium", 73},
	{"ka_GE-natia-medium", 60},
	{"kk_KZ-iseke-x_low", 27},
	{"kk_KZ-issai-high", 122},
	{"kk_KZ-raya-x_low", 27},
	{"ko_KR-kss-medium", 60},
	{"ku_TR-berfin_renas-medium", 73},
	{"lb_LU-marylux-medium", 60},
	{"lt_LT-reginute1-medium", 61},
	{"lv_LV-aivars-medium", 61},
	{"ml_IN-arjun-medium", 60},
	{"ml_IN-meera-medium", 60},
	{"mr_IN-google-medium", 73},
	{"ne_NP-chitwan-medium", 60},
	{"ne_NP-google-medium", 73},
	{"ne_NP-google-x_low", 26},
	{"nl_BE-nathalie-medium", 60},
	{"nl_BE-nathalie-x_low", 20},
	{"nl_BE-rdh-medium", 60},
	{"nl_BE-rdh-x_low", 20},
	{"nl_NL-alex-medium", 61},
	{"nl_NL-mls-medium", 73},
	{"nl_NL-mls_5809-low", 60},
	{"nl_NL-mls_7432-low", 60},
	{"nl_NL-pim-medium", 61},
	{"nl_NL-ronnie-medium", 60},
	{"no_NO-nvcc-medium", 73},
	{"no_NO-talesyntese-medium", 60},
	{"pl_PL-bass-high", 109},
	{"pl_PL-darkman-medium", 60},
	{"pl_PL-gosia-medium", 60},
	{"pl_PL-mc_speech-medium", 60},
	{"pl_PL-mls_6892-low", 60},
	{"pt_BR-cadu-medium", 60},
	{"pt_BR-edresson-low", 60},
	{"pt_BR-faber-medium", 60},
	{"pt_BR-jeff-medium", 60},
	{"pt_PT-tugão-medium", 60},
	{"ro_RO-mihai-medium", 60},
	{"ru_RU-denis-medium", 60},
	{"ru_RU-dmitri-medium", 60},
	{"ru_RU-irina-medium", 60},
	{"ru_RU-ruslan-medium", 60},
	{"sk_SK-lili-medium", 60},
	{"sl_SI-artur-medium", 60},
	{"sq_AL-edon-medium", 61},
	{"sr_RS-serbski_institut-medium", 73},
	{"sv_SE-alma-medium", 60},
	{"sv_SE-lisa-medium", 61},
	{"sv_SE-nst-medium", 60},
	{"sw_CD-lanfrica-medium", 60},
	{"te_IN-maya-medium", 60},
	{"te_IN-padmavathi-medium", 61},
	{"te_IN-venkatesh-medium", 61},
	{"th_TH-tsync2-medium", 60},
	{"tr_TR-dfki-medium", 60},
	{"uk_UA-lada-x_low", 20},
	{"uk_UA-mykyta-high", 109},
	{"uk_UA-oleksa-high", 109},
	{"uk_UA-tetiana-high", 109},
	{"uk_UA-ukrainian_tts-medium", 73},
	{"ur_PK-aegis_female-medium", 61},
	{"ur_PK-fasih-medium", 61},
	{"vi_VN-25hours_single-low", 60},
	{"vi_VN-vais1000-medium", 60},
	{"vi_VN-vivos-x_low", 27},
	{"zh_CN-chaowen-medium", 60},
	{"zh_CN-huayan-medium", 60},
	{"zh_CN-huayan-x_low", 20},
	{"zh_CN-xiao_ya-medium", 60},
}

var kokoroDefaultVoices = []string{
	"af_heart",
	"bf_emma",
	"zf_xiaobei",
	"jf_alpha",
	"ef_dora",
	"ff_siwis",
	"hf_alpha",
	"if_sara",
	"pf_dora",
}

var kokoroLanguagePrefixes = map[byte]string{
	'a': "en-US",
	'b': "en-GB",
	'e': "es",
	'f': "fr",
	'h': "hi",
	'i': "it",
	'j': "ja",
	'p': "pt-BR",
	'z': "zh",
}

func kokoroLanguage(voice string) string {
	if voice == "" {
		return ""
	}
	return kokoroLanguagePrefixes[voice[0]]
}

func piperLanguage(voice string) string {
	lang := strings.Split(voice, "-")[0]
	if !strings.Contains(lang, "_") {
		return ""
	}
	return strings.ReplaceAll(lang, "_", "-")
}

func googleLanguage(voice string) string {
	parts := strings.Split(voice, "-")
	if len(parts) <= 2 {
		return ""
	}
	first := parts[0]
	if first == "cmn" {
		first = "zh"
	}
	return first + "-" + parts[1]
}

// parseVoices extracts one or more voice IDs from a setting value (string or []any/[]string).
func parseVoices(value any) []string {
	var raw []string
	switch v := value.(type) {
	case []string:
		raw = v
	case []any:
		for _, item := range v {
			if item != nil {
				raw = append(raw, fmt.Sprint(item))
			}
		}
	case string:
		raw = []string{v}
	default:
		if value != nil {
			raw = []string{fmt.Sprint(value)}
		}
	}
	var out []string
	for _, s := range raw {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func voiceLanguages(value any, langOf func(string) string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, v := range parseVoices(value) {
		lang := langOf(v)
		if lang != "" && !seen[lang] {
			seen[lang] = true
			out = append(out, lang)
		}
	}
	return out
}

// pickVoice returns the first voice matching language by whole tag, else by
// primary language, else the first voice.
func pickVoice(value any, langOf func(string) string, language string) string {
	listed := parseVoices(value)
	tag := strings.ToLower(language)
	if tag != "" {
		base := strings.Split(tag, "-")[0]
		for _, whole := range []bool{true, false} {
			for _, v := range listed {
				lang := strings.ToLower(langOf(v))
				if whole {
					if lang == tag {
						return v
					}
				} else if strings.Split(lang, "-")[0] == base {
					return v
				}
			}
		}
	}
	if len(listed) > 0 {
		return listed[0]
	}
	return ""
}

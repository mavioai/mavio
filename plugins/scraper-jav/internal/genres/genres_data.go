// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/genre_taxonomy.py
// (CONTENT_GENRES, CONTENT_ALIASES, NON_CONTENT_GENRES, EXCLUDED_ALIASES):
// each of Peach's Chinese tags became a genre keyed jav:<slug>, named in
// four languages, whose aliases are every word Peach maps to it.

package genres

// genres is the vocabulary in Peach's order.
var genres = [...]Genre{
	{
		Key: "jav:creampie",
		Names: map[string]string{
			"ja":      "中出し",
			"zh-Hans": "中出内射",
			"zh-Hant": "中出內射",
			"en":      "Creampie",
		},
		Aliases: []string{
			"Creampie", "Creampies", "中出し", "中出", "生中出し", "生ハメ", "Cream Pies", "No Condom", "生姦", "濃厚中出し",
			"膣内射精", "半外半中出し", "ザーメン注入", "生セックス", "生SEX", "生挿入", "生", "無套內射", "无套内射", "生奸", "中出内射",
		},
	},
	{
		Key: "jav:blowjob",
		Names: map[string]string{
			"ja":      "フェラ",
			"zh-Hans": "口交",
			"zh-Hant": "口交",
			"en":      "Blowjob",
		},
		Aliases: []string{
			"Blowjob", "Blow Job", "Oral", "Oral Sex", "フェラ", "フェラチオ", "口交", "フェラ抜き", "口淫", "ノーハンド",
			"ノーハンドフェラ", "仁王立ち", "仁王立ちフェラ", "馬乗りフェラ", "バキュームフェラ", "激しいフェラ", "交互フェラ", "Wフェラ", "ご奉仕フェラ",
			"包茎フェラ", "ゴムフェラ", "フェラ顔", "フェラポーズ", "フェラ撮影会", "チンポ舐め", "玉舐め", "金玉舐め", "裏筋", "裏筋舐め", "立即口交",
			"左右口交", "里筋",
		},
	},
	{
		Key: "jav:cleanup-blowjob",
		Names: map[string]string{
			"ja":      "お掃除フェラ",
			"zh-Hans": "打扫口交",
			"zh-Hant": "打掃口交",
			"en":      "Cleanup Blowjob",
		},
		Aliases: []string{
			"お掃除フェラ", "お掃除", "掃除", "扫除", "打扫口交",
		},
	},
	{
		Key: "jav:deep-throat",
		Names: map[string]string{
			"ja":      "イラマチオ",
			"zh-Hans": "深喉",
			"zh-Hant": "深喉",
			"en":      "Deep Throat",
		},
		Aliases: []string{
			"Deep Throat", "Deepthroat", "Iramatio", "Irrumatio", "イラマチオ", "ディープスロート", "深喉",
		},
	},
	{
		Key: "jav:cunnilingus",
		Names: map[string]string{
			"ja":      "クンニ",
			"zh-Hans": "舔阴",
			"zh-Hant": "舔陰",
			"en":      "Cunnilingus",
		},
		Aliases: []string{
			"Cunnilingus", "Pussy Licking", "クンニ", "クンニリングス", "舔陰", "舔阴",
		},
	},
	{
		Key: "jav:facial",
		Names: map[string]string{
			"ja":      "顔射",
			"zh-Hans": "颜射",
			"zh-Hant": "顏射",
			"en":      "Facial",
		},
		Aliases: []string{
			"Facial", "Facials", "顔射", "BUKKAKE", "ぶっかけ", "Bukkake/Facial", "大量顔射", "顏射", "大量颜射", "颜射",
		},
	},
	{
		Key: "jav:cum-in-mouth",
		Names: map[string]string{
			"ja":      "口内発射",
			"zh-Hans": "口爆",
			"zh-Hant": "口爆",
			"en":      "Cum in Mouth",
		},
		Aliases: []string{
			"Oral Cum", "Cum in Mouth", "口内発射", "口内射精", "舌上発射", "舌上射精", "口爆",
		},
	},
	{
		Key: "jav:cum-swallowing",
		Names: map[string]string{
			"ja":      "ごっくん",
			"zh-Hans": "吞精",
			"zh-Hant": "吞精",
			"en":      "Cum Swallowing",
		},
		Aliases: []string{
			"Cum Swallowing", "Cum Swallow", "Swallowing", "Swallow", "ごっくん", "飲精", "精飲", "吞精", "精饮", "饮精",
		},
	},
	{
		Key: "jav:ejaculation",
		Names: map[string]string{
			"ja":      "射精",
			"zh-Hans": "射精",
			"zh-Hant": "射精",
			"en":      "Ejaculation",
		},
		Aliases: []string{
			"2回射精", "大量射精", "大量発射", "大量精子", "ザーメン発射", "大噴射", "精子を大噴射", "特濃ザーメン", "早漏",
			"Premature Ejaculation", "大喷射", "射精",
		},
	},
	{
		Key: "jav:cum-milking",
		Names: map[string]string{
			"ja":      "搾精",
			"zh-Hans": "榨精",
			"zh-Hant": "榨精",
			"en":      "Cum Milking",
		},
		Aliases: []string{
			"精子を搾り取", "精子を搾り取って", "精子を搾り", "搾り取", "ザーメン搾り取", "精液搾り", "榨精",
		},
	},
	{
		Key: "jav:handjob",
		Names: map[string]string{
			"ja":      "手コキ",
			"zh-Hans": "手交",
			"zh-Hant": "手交",
			"en":      "Handjob",
		},
		Aliases: []string{
			"Handjob", "Hand Job", "Fingering", "手コキ", "指マン", "手マン", "手指插入", "手交",
		},
	},
	{
		Key: "jav:titjob",
		Names: map[string]string{
			"ja":      "パイズリ",
			"zh-Hans": "乳交",
			"zh-Hant": "乳交",
			"en":      "Titjob",
		},
		Aliases: []string{
			"Titty Fuck", "Tit Fuck", "Titjob", "Paizuri", "パイズリ", "挟射", "馬乗りパイズリ", "着衣パイズリ", "乳交",
		},
	},
	{
		Key: "jav:footjob",
		Names: map[string]string{
			"ja":      "足コキ",
			"zh-Hans": "足交",
			"zh-Hant": "足交",
			"en":      "Footjob",
		},
		Aliases: []string{
			"Footjob", "Foot Job", "足コキ", "足交",
		},
	},
	{
		Key: "jav:squirting",
		Names: map[string]string{
			"ja":      "潮吹き",
			"zh-Hans": "潮吹",
			"zh-Hant": "潮吹",
			"en":      "Squirting",
		},
		Aliases: []string{
			"Squirting", "Squirts", "Squirt", "潮吹き", "潮吹き娘", "潮吹",
		},
	},
	{
		Key: "jav:lactation",
		Names: map[string]string{
			"ja":      "母乳",
			"zh-Hans": "母乳",
			"zh-Hant": "母乳",
			"en":      "Lactation",
		},
		Aliases: []string{
			"母乳", "Lactation", "Breast Milk",
		},
	},
	{
		Key: "jav:scat",
		Names: map[string]string{
			"ja":      "スカトロ",
			"zh-Hans": "排泄",
			"zh-Hant": "排泄",
			"en":      "Scat",
		},
		Aliases: []string{
			"スカトロ", "Scat", "浣腸", "Enema", "排便", "食糞", "灌腸", "糞便", "浣肠", "灌肠", "粪便", "食粪", "排泄",
		},
	},
	{
		Key: "jav:fisting",
		Names: map[string]string{
			"ja":      "フィスト",
			"zh-Hans": "拳交",
			"zh-Hant": "拳交",
			"en":      "Fisting",
		},
		Aliases: []string{
			"フィストファック", "フィスト", "Fisting", "拳交",
		},
	},
	{
		Key: "jav:threesome",
		Names: map[string]string{
			"ja":      "3P・4P",
			"zh-Hans": "3P多人",
			"zh-Hant": "3P多人",
			"en":      "Threesome & Foursome",
		},
		Aliases: []string{
			"W姦", "Threesome / Foursome", "Threesome", "Foursome", "3P・4P", "3P/4P", "3P", "4P", "兩女一男",
			"兩男一女", "兩男兩女", "w奸", "两女一男", "两男一女", "两男两女", "3P多人",
		},
	},
	{
		Key: "jav:cowgirl",
		Names: map[string]string{
			"ja":      "騎乗位",
			"zh-Hans": "骑乘",
			"zh-Hant": "騎乘",
			"en":      "Cowgirl",
		},
		Aliases: []string{
			"高速騎乗位", "Cowgirl", "Reverse Cowgirl", "Girl on Top", "Woman on Top", "騎乗位", "馬乗り", "女上位",
			"騎乘位", "背部騎乘位", "立即騎乘", "立即骑乘", "背部骑乘位", "骑乗位", "骑乘位", "高速骑乗位", "骑乘",
		},
	},
	{
		Key: "jav:sex-toys",
		Names: map[string]string{
			"ja":      "大人のおもちゃ",
			"zh-Hans": "性玩具",
			"zh-Hant": "性玩具",
			"en":      "Sex Toys",
		},
		Aliases: []string{
			"オナホール", "Sex Toy", "Sex Toys", "Adult Toys", "Toys", "大人のおもちゃ", "おもちゃ", "オモチャ", "Vibrator",
			"Big Vibrator", "Egg Vibrator", "Dildo", "ディルド", "Pinkrotor", "Pink Rotor", "ピンクローター", "バイブ",
			"ローター", "電マ", "オナホ", "オナホコキ", "ローター責め", "ペニスポンプ", "コックリング", "アナルプラグ", "アナルしっぽ", "異物挿入",
			"Object Insertion", "玩具", "跳蛋", "按摩棒", "女優按摩棒", "插入異物", "假陽具", "假阳具", "女优按摩棒", "异物挿入", "插入异物",
			"性玩具",
		},
	},
	{
		Key: "jav:gap-moe",
		Names: map[string]string{
			"ja":      "ギャップ萌え",
			"zh-Hans": "反差",
			"zh-Hant": "反差",
			"en":      "Gap Moe",
		},
		Aliases: []string{
			"ギャプ萌え", "反差",
		},
	},
	{
		Key: "jav:quickie",
		Names: map[string]string{
			"ja":      "即ハメ",
			"zh-Hans": "直接进入",
			"zh-Hant": "直接進入",
			"en":      "Quickie",
		},
		Aliases: []string{
			"即ハメ", "Quickie", "直接进入",
		},
	},
	{
		Key: "jav:dirty-talk",
		Names: map[string]string{
			"ja":      "淫語",
			"zh-Hans": "淫语",
			"zh-Hant": "淫語",
			"en":      "Dirty Talk",
		},
		Aliases: []string{
			"オナサポ", "Masturbation Support", "淫語", "Dirty Talk", "淫语",
		},
	},
	{
		Key: "jav:masturbation",
		Names: map[string]string{
			"ja":      "オナニー",
			"zh-Hans": "自慰",
			"zh-Hant": "自慰",
			"en":      "Masturbation",
		},
		Aliases: []string{
			"Masturbation", "Masterbation", "オナニー", "自慰", "手淫", "淫蕩手淫", "打手槍", "打手枪", "淫荡手淫", //nolint:misspell // a site writes it so
		},
	},
	{
		Key: "jav:anal-sex",
		Names: map[string]string{
			"ja":      "アナルセックス",
			"zh-Hans": "肛交",
			"zh-Hant": "肛交",
			"en":      "Anal Sex",
		},
		Aliases: []string{
			"Anal Sex", "アナルセックス", "アナルファック", "AF", "ATM", "アナル中出し", "肛交",
		},
	},
	{
		Key: "jav:anal-play",
		Names: map[string]string{
			"ja":      "アナル",
			"zh-Hans": "屁眼",
			"zh-Hant": "屁眼",
			"en":      "Anal Play",
		},
		Aliases: []string{
			"Anal Play", "Anal", "アナル", "アナル責め", "アナルシリーズ", "肛門・肛交", "屁眼",
		},
	},
	{
		Key: "jav:rimming",
		Names: map[string]string{
			"ja":      "アナル舐め",
			"zh-Hans": "毒龙",
			"zh-Hant": "毒龍",
			"en":      "Rimming",
		},
		Aliases: []string{
			"アナル舐め", "毒龙",
		},
	},
	{
		Key: "jav:glans-teasing",
		Names: map[string]string{
			"ja":      "亀頭責め",
			"zh-Hans": "龟头责",
			"zh-Hant": "龜頭責",
			"en":      "Glans Teasing",
		},
		Aliases: []string{
			"亀頭責め", "龟头责",
		},
	},
	{
		Key: "jav:double-penetration",
		Names: map[string]string{
			"ja":      "2穴挿入",
			"zh-Hans": "双洞齐插",
			"zh-Hant": "雙洞齊插",
			"en":      "Double Penetration",
		},
		Aliases: []string{
			"2穴挿入", "Double Penetrations", "Double Penetration", "二穴同入", "二穴同插", "双洞齐插",
		},
	},
	{
		Key: "jav:armpit",
		Names: map[string]string{
			"ja":      "腋",
			"zh-Hans": "腋",
			"zh-Hant": "腋",
			"en":      "Armpit",
		},
		Aliases: []string{
			"腋コキ", "わき", "腋見せフェチ", "腋",
		},
	},
	{
		Key: "jav:missionary",
		Names: map[string]string{
			"ja":      "正常位",
			"zh-Hans": "传教士",
			"zh-Hant": "傳教士",
			"en":      "Missionary",
		},
		Aliases: []string{
			"正常位", "传教士",
		},
	},
	{
		Key: "jav:pounding",
		Names: map[string]string{
			"ja":      "ピストン",
			"zh-Hans": "打桩",
			"zh-Hant": "打樁",
			"en":      "Pounding",
		},
		Aliases: []string{
			"ピストン", "ガン突き", "打桩",
		},
	},
	{
		Key: "jav:doggy-style",
		Names: map[string]string{
			"ja":      "バック",
			"zh-Hans": "后入",
			"zh-Hant": "後入",
			"en":      "Doggy Style",
		},
		Aliases: []string{
			"Doggystyle", "Doggy Style", "Doggy-Style", "Doggy", "Strong Doggy Style",
			"Standing Doggy Style", "バック", "後背位", "後入", "背後插入", "站立後入", "后入", "后背位", "站立后入", "背后插入",
		},
	},
	{
		Key: "jav:ekiben",
		Names: map[string]string{
			"ja":      "駅弁",
			"zh-Hans": "火车便当",
			"zh-Hant": "火車便當",
			"en":      "Ekiben",
		},
		Aliases: []string{
			"駅弁", "駅弁ファック", "Lunch Box Fuck", "火车便当",
		},
	},
	{
		Key: "jav:pov",
		Names: map[string]string{
			"ja":      "主観",
			"zh-Hans": "主观视角",
			"zh-Hant": "主觀視角",
			"en":      "POV",
		},
		Aliases: []string{
			"POV", "Gonzo", "主観", "ハメ撮り", "主觀視角", "生ハメ撮り", "第一人稱攝影", "第一人稱視角(POV)", "主观视角", "第一人称摄影",
			"第一人称视角(pov)",
		},
	},
	{
		Key: "jav:orgy",
		Names: map[string]string{
			"ja":      "乱交",
			"zh-Hans": "多人",
			"zh-Hant": "多人",
			"en":      "Orgy",
		},
		Aliases: []string{
			"Orgy", "Gangbang", "Gang Bang", "Group Sex", "乱交", "G*******g", "Harem", "ハーレム", "多P", "濫交",
			"輪姦", "滥交", "轮奸", "多人",
		},
	},
	{
		Key: "jav:lesbian",
		Names: map[string]string{
			"ja":      "レズ",
			"zh-Hans": "百合",
			"zh-Hant": "百合",
			"en":      "Lesbian",
		},
		Aliases: []string{
			"Lesbian", "Lesbians", "レズ", "レズビアン", "レズキス", "女同性戀", "女同接吻", "女同性恋", "百合",
		},
	},
	{
		Key: "jav:kissing",
		Names: map[string]string{
			"ja":      "キス・接吻",
			"zh-Hans": "接吻",
			"zh-Hant": "接吻",
			"en":      "Kissing",
		},
		Aliases: []string{
			"Kiss", "Kissing", "キス", "キス・接吻", "接吻", "Kiss Kiss",
		},
	},
	{
		Key: "jav:facesitting",
		Names: map[string]string{
			"ja":      "顔面騎乗",
			"zh-Hans": "颜面骑乘",
			"zh-Hant": "顏面騎乘",
			"en":      "Facesitting",
		},
		Aliases: []string{
			"Sitting on Face", "Facesitting", "Face Sitting", "顔面騎乗", "顏面騎乘", "颜面骑乗", "颜面骑乘",
		},
	},
	{
		Key: "jav:sixty-nine",
		Names: map[string]string{
			"ja":      "シックスナイン",
			"zh-Hans": "69",
			"zh-Hant": "69",
			"en":      "69",
		},
		Aliases: []string{
			"69", "シックスナイン",
		},
	},
	{
		Key: "jav:peeing",
		Names: map[string]string{
			"ja":      "放尿・お漏らし",
			"zh-Hans": "放尿",
			"zh-Hant": "放尿",
			"en":      "Peeing",
		},
		Aliases: []string{
			"Peeing", "Pissing", "Golden Shower", "放尿", "おしっこ", "お漏らし", "小便", "放尿・お漏らし", "Urination", "尿失禁",
		},
	},
	{
		Key: "jav:genital-close-up",
		Names: map[string]string{
			"ja":      "局部アップ",
			"zh-Hans": "局部特写",
			"zh-Hant": "局部特寫",
			"en":      "Genital Close-Up",
		},
		Aliases: []string{
			"局部アップ", "Close Up", "Close-Up", "Genital Close-Up", "アップ", "くぱぁ", "局部特寫", "局部特写",
		},
	},
	{
		Key: "jav:big-tits",
		Names: map[string]string{
			"ja":      "巨乳",
			"zh-Hans": "巨乳",
			"zh-Hant": "巨乳",
			"en":      "Big Tits",
		},
		Aliases: []string{
			"Big Tits", "Big Tits Lover", "Big Boobs", "Busty", "巨乳", "Fカップ", "Huge Tits", "Huge Boobs",
			"爆乳", "Hカップ", "美巨乳", "天然美巨乳", "美爆乳", "超乳", "巨乳爆乳",
		},
	},
	{
		Key: "jav:small-tits",
		Names: map[string]string{
			"ja":      "貧乳・微乳",
			"zh-Hans": "贫乳",
			"zh-Hant": "貧乳",
			"en":      "Small Tits",
		},
		Aliases: []string{
			"美貧乳", "Small Tits", "Tiny Tits", "Flat Chest", "貧乳", "貧乳・微乳", "微乳", "ちっぱい", "平胸", "美贫乳", "贫乳",
		},
	},
	{
		Key: "jav:beautiful-tits",
		Names: map[string]string{
			"ja":      "美乳",
			"zh-Hans": "美乳",
			"zh-Hant": "美乳",
			"en":      "Beautiful Tits",
		},
		Aliases: []string{
			"Beautiful Tits", "Beautiful Breasts", "Nice Tits", "美乳",
		},
	},
	{
		Key: "jav:skinny-busty",
		Names: map[string]string{
			"ja":      "ガリボイン",
			"zh-Hans": "瘦巨乳",
			"zh-Hant": "瘦巨乳",
			"en":      "Skinny with Big Tits",
		},
		Aliases: []string{
			"ガリボイン", "瘦巨乳",
		},
	},
	{
		Key: "jav:rocket-tits",
		Names: map[string]string{
			"ja":      "ロケット乳",
			"zh-Hans": "火箭乳",
			"zh-Hant": "火箭乳",
			"en":      "Rocket Tits",
		},
		Aliases: []string{
			"ロケット乳", "火箭乳",
		},
	},
	{
		Key: "jav:pointy-tits",
		Names: map[string]string{
			"ja":      "尖がりオッパイ",
			"zh-Hans": "尖乳",
			"zh-Hant": "尖乳",
			"en":      "Pointy Tits",
		},
		Aliases: []string{
			"尖がりオッパイ", "尖乳",
		},
	},
	{
		Key: "jav:saggy-tits",
		Names: map[string]string{
			"ja":      "垂れ乳",
			"zh-Hans": "下垂乳",
			"zh-Hant": "下垂乳",
			"en":      "Saggy Tits",
		},
		Aliases: []string{
			"垂れ乳", "下垂乳",
		},
	},
	{
		Key: "jav:long-saggy-tits",
		Names: map[string]string{
			"ja":      "垂れ長乳",
			"zh-Hans": "长垂乳",
			"zh-Hant": "長垂乳",
			"en":      "Long Saggy Tits",
		},
		Aliases: []string{
			"垂れ長乳", "长垂乳",
		},
	},
	{
		Key: "jav:sexy-breasts",
		Names: map[string]string{
			"ja":      "エロ乳房",
			"zh-Hans": "色气乳房",
			"zh-Hant": "色氣乳房",
			"en":      "Sexy Breasts",
		},
		Aliases: []string{
			"エロ乳房", "色气乳房",
		},
	},
	{
		Key: "jav:beautiful-areolae",
		Names: map[string]string{
			"ja":      "美乳輪",
			"zh-Hans": "美乳晕",
			"zh-Hant": "美乳暈",
			"en":      "Beautiful Areolae",
		},
		Aliases: []string{
			"美乳輪", "美人輪", "美乳轮", "美人轮", "美乳晕",
		},
	},
	{
		Key: "jav:big-areolae",
		Names: map[string]string{
			"ja":      "デカ乳輪",
			"zh-Hans": "大乳晕",
			"zh-Hant": "大乳暈",
			"en":      "Big Areolae",
		},
		Aliases: []string{
			"巨乳輪", "巨大乳輪", "デカ乳輪", "巨乳轮", "巨大乳轮", "大乳晕",
		},
	},
	{
		Key: "jav:puffy-nipples",
		Names: map[string]string{
			"ja":      "パフィーニップル",
			"zh-Hans": "凸乳晕",
			"zh-Hant": "凸乳暈",
			"en":      "Puffy Nipples",
		},
		Aliases: []string{
			"パフィーニップル", "凸乳晕",
		},
	},
	{
		Key: "jav:sexy-nipples",
		Names: map[string]string{
			"ja":      "エロ乳首",
			"zh-Hans": "色气乳头",
			"zh-Hant": "色氣乳頭",
			"en":      "Sexy Nipples",
		},
		Aliases: []string{
			"エロ乳首", "色气乳头",
		},
	},
	{
		Key: "jav:big-nipples",
		Names: map[string]string{
			"ja":      "デカ乳首",
			"zh-Hans": "大乳头",
			"zh-Hant": "大乳頭",
			"en":      "Big Nipples",
		},
		Aliases: []string{
			"デカ乳首", "大乳头",
		},
	},
	{
		Key: "jav:beautiful-nipples",
		Names: map[string]string{
			"ja":      "美乳首",
			"zh-Hans": "美乳头",
			"zh-Hant": "美乳頭",
			"en":      "Beautiful Nipples",
		},
		Aliases: []string{
			"美乳首", "美乳头",
		},
	},
	{
		Key: "jav:inverted-nipples",
		Names: map[string]string{
			"ja":      "陥没乳首",
			"zh-Hans": "凹陷乳头",
			"zh-Hant": "凹陷乳頭",
			"en":      "Inverted Nipples",
		},
		Aliases: []string{
			"陥没乳首", "陥没チクビ", "凹陷乳头",
		},
	},
	{
		Key: "jav:erect-nipples",
		Names: map[string]string{
			"ja":      "勃起乳首",
			"zh-Hans": "勃起乳头",
			"zh-Hant": "勃起乳頭",
			"en":      "Erect Nipples",
		},
		Aliases: []string{
			"勃起乳首", "勃起乳头",
		},
	},
	{
		Key: "jav:sensitive-nipples",
		Names: map[string]string{
			"ja":      "敏感乳首",
			"zh-Hans": "敏感乳头",
			"zh-Hant": "敏感乳頭",
			"en":      "Sensitive Nipples",
		},
		Aliases: []string{
			"敏感乳首", "敏感乳头",
		},
	},
	{
		Key: "jav:dark-nipples",
		Names: map[string]string{
			"ja":      "黒乳首",
			"zh-Hans": "深色乳头",
			"zh-Hant": "深色乳頭",
			"en":      "Dark Nipples",
		},
		Aliases: []string{
			"黒乳首", "深色乳头",
		},
	},
	{
		Key: "jav:long-nipples",
		Names: map[string]string{
			"ja":      "長乳首",
			"zh-Hans": "长乳头",
			"zh-Hant": "長乳頭",
			"en":      "Long Nipples",
		},
		Aliases: []string{
			"長乳首", "长乳首", "长乳头",
		},
	},
	{
		Key: "jav:breast-implants",
		Names: map[string]string{
			"ja":      "豊胸",
			"zh-Hans": "隆胸",
			"zh-Hant": "隆胸",
			"en":      "Breast Implants",
		},
		Aliases: []string{
			"偽乳", "偽乳(豊胸乳)", "豊胸", "豊胸乳", "伪乳", "伪乳(豊胸乳)", "隆胸",
		},
	},
	{
		Key: "jav:nice-ass",
		Names: map[string]string{
			"ja":      "美尻",
			"zh-Hans": "美臀",
			"zh-Hant": "美臀",
			"en":      "Nice Ass",
		},
		Aliases: []string{
			"Ass Lover", "Butt", "Nice Ass", "美尻", "尻", "お尻", "尻フェチ", "美臀", "漂亮屁股",
		},
	},
	{
		Key: "jav:big-ass",
		Names: map[string]string{
			"ja":      "巨尻",
			"zh-Hans": "巨臀",
			"zh-Hant": "巨臀",
			"en":      "Big Ass",
		},
		Aliases: []string{
			"巨尻", "デ●尻", "Big Asses", "Big Ass", "大屁股", "巨臀",
		},
	},
	{
		Key: "jav:big-beautiful-ass",
		Names: map[string]string{
			"ja":      "美巨尻",
			"zh-Hans": "美巨臀",
			"zh-Hant": "美巨臀",
			"en":      "Big Beautiful Ass",
		},
		Aliases: []string{
			"美巨尻", "美巨臀",
		},
	},
	{
		Key: "jav:beautiful-legs",
		Names: map[string]string{
			"ja":      "美脚",
			"zh-Hans": "美腿",
			"zh-Hant": "美腿",
			"en":      "Beautiful Legs",
		},
		Aliases: []string{
			"Legs", "Beautiful Leg", "Beautiful Legs", "Nice Legs", "美脚", "美腳", "美腿",
		},
	},
	{
		Key: "jav:foot-fetish",
		Names: map[string]string{
			"ja":      "足フェチ",
			"zh-Hans": "恋足",
			"zh-Hant": "戀足",
			"en":      "Foot Fetish",
		},
		Aliases: []string{
			"Foot Fetish", "足フェチ", "脚フェチ", "Feet", "足", "足の裏", "足裏", "足指", "足里", "恋足",
		},
	},
	{
		Key: "jav:slender",
		Names: map[string]string{
			"ja":      "スレンダー",
			"zh-Hans": "苗条",
			"zh-Hant": "苗條",
			"en":      "Slender",
		},
		Aliases: []string{
			"Slender", "Slim", "Skinny", "スレンダー", "細身", "苗條", "细身", "苗条",
		},
	},
	{
		Key: "jav:voluptuous",
		Names: map[string]string{
			"ja":      "グラマー",
			"zh-Hans": "丰满",
			"zh-Hant": "豐滿",
			"en":      "Voluptuous",
		},
		Aliases: []string{
			"Chubby", "Plump", "ぽっちゃり", "むっちり", "Glamorous Body", "グラマー", "グラマラス", "肉肉女", "丰满",
		},
	},
	{
		Key: "jav:petite",
		Names: map[string]string{
			"ja":      "小柄",
			"zh-Hans": "娇小",
			"zh-Hant": "嬌小",
			"en":      "Petite",
		},
		Aliases: []string{
			"Tiny Girl", "Petite", "小柄", "低身長", "ミニマム", "ミニ系", "Youthful", "瘦小身型", "低身长", "娇小",
		},
	},
	{
		Key: "jav:tall",
		Names: map[string]string{
			"ja":      "長身",
			"zh-Hans": "高个",
			"zh-Hant": "高個",
			"en":      "Tall",
		},
		Aliases: []string{
			"Tall Girl", "Tall", "長身", "高身長", "高身長グラマラス", "高挑", "高挑身材", "长身", "高身长", "高个",
		},
	},
	{
		Key: "jav:beautiful-skin",
		Names: map[string]string{
			"ja":      "美肌",
			"zh-Hans": "美肌",
			"zh-Hant": "美肌",
			"en":      "Beautiful Skin",
		},
		Aliases: []string{
			"Beautiful Skin", "美肌", "美肌・美白",
		},
	},
	{
		Key: "jav:ahegao",
		Names: map[string]string{
			"ja":      "アヘ顔",
			"zh-Hans": "阿黑颜",
			"zh-Hant": "阿黑顏",
			"en":      "Ahegao",
		},
		Aliases: []string{
			"Ahegao", "アヘ顔", "阿黑颜",
		},
	},
	{
		Key: "jav:sweaty",
		Names: map[string]string{
			"ja":      "汗だく",
			"zh-Hans": "汗湿",
			"zh-Hant": "汗濕",
			"en":      "Sweaty",
		},
		Aliases: []string{
			"Sweaty", "Sweat", "Sweating", "汗だく", "汗", "流汗", "汗湿",
		},
	},
	{
		Key: "jav:beautiful-pussy",
		Names: map[string]string{
			"ja":      "美マン",
			"zh-Hans": "美穴",
			"zh-Hant": "美穴",
			"en":      "Beautiful Pussy",
		},
		Aliases: []string{
			"Nice Pussy", "Beautiful Pussy", "美マン", "スジマン", "美穴",
		},
	},
	{
		Key: "jav:big-cock",
		Names: map[string]string{
			"ja":      "巨根",
			"zh-Hans": "巨根",
			"zh-Hant": "巨根",
			"en":      "Big Cock",
		},
		Aliases: []string{
			"Big Cock", "Big Dick", "巨根", "デカチン", "巨ちん", "デカチン・巨根", "Huge Dick - Large Dick", "巨大陰莖",
			"巨大阴茎",
		},
	},
	{
		Key: "jav:beautiful-girl",
		Names: map[string]string{
			"ja":      "美少女",
			"zh-Hans": "高颜值",
			"zh-Hant": "高顏值",
			"en":      "Beautiful Girl",
		},
		Aliases: []string{
			"Beautiful Girl", "Beauty", "美少女", "美少女系", "美女", "美人", "美人名女優", "美顔", "Pretty Face",
			"Pretty Girl", "美人名女优", "美颜", "高颜值",
		},
	},
	{
		Key: "jav:neat-and-clean",
		Names: map[string]string{
			"ja":      "清楚",
			"zh-Hans": "清纯",
			"zh-Hant": "清純",
			"en":      "Neat and Clean",
		},
		Aliases: []string{
			"清楚", "清楚系", "清純", "清純系", "Neat and Clean", "清纯", "清纯系",
		},
	},
	{
		Key: "jav:cute",
		Names: map[string]string{
			"ja":      "可愛い",
			"zh-Hans": "可爱",
			"zh-Hant": "可愛",
			"en":      "Cute",
		},
		Aliases: []string{
			"可愛い", "かわいい", "可愛い系", "かわいい系", "Cute", "激カワ", "可爱",
		},
	},
	{
		Key: "jav:hairy",
		Names: map[string]string{
			"ja":      "剛毛",
			"zh-Hans": "多毛",
			"zh-Hant": "多毛",
			"en":      "Hairy",
		},
		Aliases: []string{
			"剛毛", "天然陰毛", "陰毛あり", "未処理マ○毛", "尻毛", "多毛", "刚毛", "天然阴毛",
		},
	},
	{
		Key: "jav:fair-skin",
		Names: map[string]string{
			"ja":      "色白",
			"zh-Hans": "白皙",
			"zh-Hant": "白皙",
			"en":      "Fair Skin",
		},
		Aliases: []string{
			"色白", "美白", "白い肌", "Light Skin", "雪白皮膚", "雪白皮肤", "白皙",
		},
	},
	{
		Key: "jav:slim-waist",
		Names: map[string]string{
			"ja":      "くびれ",
			"zh-Hans": "细腰",
			"zh-Hant": "細腰",
			"en":      "Slim Waist",
		},
		Aliases: []string{
			"くびれ", "クビレ", "细腰",
		},
	},
	{
		Key: "jav:dynamite-body",
		Names: map[string]string{
			"ja":      "ダイナマイトボディ",
			"zh-Hans": "火辣身材",
			"zh-Hant": "火辣身材",
			"en":      "Dynamite Body",
		},
		Aliases: []string{
			"ダイナマイトボディ", "ダイナマイトボディー", "火辣身材",
		},
	},
	{
		Key: "jav:sexy-body",
		Names: map[string]string{
			"ja":      "エロボディ",
			"zh-Hans": "色气身材",
			"zh-Hant": "色氣身材",
			"en":      "Sexy Body",
		},
		Aliases: []string{
			"エロボディ", "色气身材",
		},
	},
	{
		Key: "jav:slightly-chubby",
		Names: map[string]string{
			"ja":      "ややぽちゃ",
			"zh-Hans": "微胖",
			"zh-Hant": "微胖",
			"en":      "Slightly Chubby",
		},
		Aliases: []string{
			"ぽちゃ", "ややポチャ", "ややぽちゃ", "微胖",
		},
	},
	{
		Key: "jav:flexible-body",
		Names: map[string]string{
			"ja":      "軟体",
			"zh-Hans": "身体柔软",
			"zh-Hant": "身體柔軟",
			"en":      "Flexible Body",
		},
		Aliases: []string{
			"軟体", "腰が柔らかい", "Y字バランス", "Flexible body", "软体", "身体柔软",
		},
	},
	{
		Key: "jav:mixed-race",
		Names: map[string]string{
			"ja":      "ハーフ",
			"zh-Hans": "混血",
			"zh-Hant": "混血",
			"en":      "Mixed Race",
		},
		Aliases: []string{
			"ハーフ", "混血美女", "混血",
		},
	},
	{
		Key: "jav:tattoo",
		Names: map[string]string{
			"ja":      "タトゥー",
			"zh-Hans": "纹身",
			"zh-Hant": "紋身",
			"en":      "Tattoo",
		},
		Aliases: []string{
			"タトゥー", "刺青", "刺青紋身", "刺青纹身", "纹身",
		},
	},
	{
		Key: "jav:big-labia",
		Names: map[string]string{
			"ja":      "デカビラ",
			"zh-Hans": "大阴唇",
			"zh-Hant": "大陰唇",
			"en":      "Big Labia",
		},
		Aliases: []string{
			"ビラマン", "デカビラ", "大阴唇",
		},
	},
	{
		Key: "jav:dark-pussy",
		Names: map[string]string{
			"ja":      "グロマン",
			"zh-Hans": "深色阴部",
			"zh-Hant": "深色陰部",
			"en":      "Dark Pussy",
		},
		Aliases: []string{
			"グロマン", "深色阴部",
		},
	},
	{
		Key: "jav:exquisite-pussy",
		Names: map[string]string{
			"ja":      "名器",
			"zh-Hans": "名器",
			"zh-Hant": "名器",
			"en":      "Exquisite Pussy",
		},
		Aliases: []string{
			"名器",
		},
	},
	{
		Key: "jav:anime-voice",
		Names: map[string]string{
			"ja":      "アニメ声",
			"zh-Hans": "动漫音",
			"zh-Hant": "動漫音",
			"en":      "Anime Voice",
		},
		Aliases: []string{
			"アニメ声", "动漫音",
		},
	},
	{
		Key: "jav:baby-voice",
		Names: map[string]string{
			"ja":      "可愛い声",
			"zh-Hans": "娃娃音",
			"zh-Hant": "娃娃音",
			"en":      "Baby Voice",
		},
		Aliases: []string{
			"可愛い声", "娃娃音",
		},
	},
	{
		Key: "jav:abs",
		Names: map[string]string{
			"ja":      "腹筋",
			"zh-Hans": "腹肌",
			"zh-Hant": "腹肌",
			"en":      "Abs",
		},
		Aliases: []string{
			"腹筋", "筋肉", "Muscular", "腹肌",
		},
	},
	{
		Key: "jav:black-hair",
		Names: map[string]string{
			"ja":      "黒髪",
			"zh-Hans": "黑发",
			"zh-Hant": "黑髮",
			"en":      "Black Hair",
		},
		Aliases: []string{
			"黒髪", "黑发",
		},
	},
	{
		Key: "jav:sensitive-body",
		Names: map[string]string{
			"ja":      "敏感",
			"zh-Hans": "敏感体质",
			"zh-Hant": "敏感體質",
			"en":      "Sensitive Body",
		},
		Aliases: []string{
			"敏感", "ポルチオ", "G-Spot", "敏感体质",
		},
	},
	{
		Key: "jav:shaved-pussy",
		Names: map[string]string{
			"ja":      "パイパン",
			"zh-Hans": "白虎",
			"zh-Hant": "白虎",
			"en":      "Shaved Pussy",
		},
		Aliases: []string{
			"Shaved Pussy", "Shaved", "パイパン", "ぱいぱん", "剃毛", "無毛", "白虎", "无毛",
		},
	},
	{
		Key: "jav:lookalike",
		Names: map[string]string{
			"ja":      "そっくりさん",
			"zh-Hans": "明星脸",
			"zh-Hant": "明星臉",
			"en":      "Lookalike",
		},
		Aliases: []string{
			"そっくりさん", "Lookalike", "明星臉", "明星脸",
		},
	},
	{
		Key: "jav:cat-ears",
		Names: map[string]string{
			"ja":      "猫耳",
			"zh-Hans": "猫耳",
			"zh-Hant": "貓耳",
			"en":      "Cat Ears",
		},
		Aliases: []string{
			"猫耳", "貓耳女", "猫耳女",
		},
	},
	{
		Key: "jav:glasses",
		Names: map[string]string{
			"ja":      "メガネ",
			"zh-Hans": "眼镜",
			"zh-Hant": "眼鏡",
			"en":      "Glasses",
		},
		Aliases: []string{
			"Glasses", "眼鏡", "メガネ", "めがね", "眼鏡娘", "眼镜", "眼镜娘",
		},
	},
	{
		Key: "jav:pantyhose",
		Names: map[string]string{
			"ja":      "パンスト・タイツ",
			"zh-Hans": "丝袜",
			"zh-Hant": "絲襪",
			"en":      "Pantyhose",
		},
		Aliases: []string{
			"Pantyhose", "Stockings", "パンスト・タイツ", "パンスト", "タイツ", "ストッキング", "ニーソックス", "黒パンスト", "Net tights",
			"網タイツ", "絲襪", "過膝襪", "絲襪、過膝襪", "連褲襪", "漁網褲襪", "丝袜", "丝袜、过膝袜", "渔网裤袜", "过膝袜", "连裤袜",
		},
	},
	{
		Key: "jav:uniform",
		Names: map[string]string{
			"ja":      "制服",
			"zh-Hans": "制服",
			"zh-Hant": "制服",
			"en":      "Uniform",
		},
		Aliases: []string{
			"Uniform", "Uniforms", "Academy Uniform", "School Uniform", "Sailor Uniform", "制服", "セーラー服",
			"学生服", "セーラー", "水手服", "校服", "製服", "女子高生製服", "女子高生制服",
		},
	},
	{
		Key: "jav:business-suit",
		Names: map[string]string{
			"ja":      "ビジネススーツ",
			"zh-Hans": "OL制服",
			"zh-Hant": "OL制服",
			"en":      "Business Suit",
		},
		Aliases: []string{
			"スーツ", "ビジネススーツ", "Business Suit", "OL制服",
		},
	},
	{
		Key: "jav:miniskirt",
		Names: map[string]string{
			"ja":      "ミニスカ",
			"zh-Hans": "迷你裙",
			"zh-Hant": "迷你裙",
			"en":      "Miniskirt",
		},
		Aliases: []string{
			"ミニスカ", "Miniskirt", "迷你裙",
		},
	},
	{
		Key: "jav:lingerie",
		Names: map[string]string{
			"ja":      "ランジェリー",
			"zh-Hans": "情趣内衣",
			"zh-Hant": "情趣內衣",
			"en":      "Lingerie",
		},
		Aliases: []string{
			"Lingerie", "Underwear", "ランジェリー", "下着", "猫ランジェリー", "コルセット", "內衣", "内衣", "情趣内衣",
		},
	},
	{
		Key: "jav:leather-latex",
		Names: map[string]string{
			"ja":      "ボンテージ",
			"zh-Hans": "皮衣皮裙",
			"zh-Hant": "皮衣皮裙",
			"en":      "Leather & Latex",
		},
		Aliases: []string{
			"ボンテージ", "エナメル", "皮衣皮裙",
		},
	},
	{
		Key: "jav:swimsuit",
		Names: map[string]string{
			"ja":      "水着",
			"zh-Hans": "泳装",
			"zh-Hant": "泳裝",
			"en":      "Swimsuit",
		},
		Aliases: []string{
			"Swimsuit", "Swimsuits", "School Swimsuits", "Bikini", "水着", "スクール水着", "ビキニ", "競泳水着", "泳裝",
			"學校泳裝", "比基尼", "学校泳装", "泳装", "竞泳水着",
		},
	},
	{
		Key: "jav:gym-clothes",
		Names: map[string]string{
			"ja":      "体操着・ブルマ",
			"zh-Hans": "体操服",
			"zh-Hant": "體操服",
			"en":      "Gym Clothes",
		},
		Aliases: []string{
			"Leotards", "Gym Clothes", "ブルマ", "体操着・ブルマ", "レオタード", "体操着", "体操服",
		},
	},
	{
		Key: "jav:bunny-girl",
		Names: map[string]string{
			"ja":      "バニーガール",
			"zh-Hans": "兔女郎",
			"zh-Hant": "兔女郎",
			"en":      "Bunny Girl",
		},
		Aliases: []string{
			"Bunny Girl", "バニーガール", "バニー", "兔女郎",
		},
	},
	{
		Key: "jav:chinese-dress",
		Names: map[string]string{
			"ja":      "チャイナドレス",
			"zh-Hans": "旗袍汉服",
			"zh-Hant": "旗袍漢服",
			"en":      "Chinese Dress",
		},
		Aliases: []string{
			"Chinese Dress", "チャイナドレス", "旗袍", "旗袍汉服",
		},
	},
	{
		Key: "jav:wedding-dress",
		Names: map[string]string{
			"ja":      "ウェディングドレス",
			"zh-Hans": "婚纱",
			"zh-Hant": "婚紗",
			"en":      "Wedding Dress",
		},
		Aliases: []string{
			"Bride", "Wedding Dress", "花嫁", "ウェディングドレス", "婚紗禮服", "婚纱礼服", "婚纱",
		},
	},
	{
		Key: "jav:kimono",
		Names: map[string]string{
			"ja":      "着物・浴衣",
			"zh-Hans": "和服浴衣",
			"zh-Hant": "和服浴衣",
			"en":      "Kimono & Yukata",
		},
		Aliases: []string{
			"Kimono", "Yukata", "着物", "浴衣", "和服・浴衣", "着物・浴衣", "和服", "和服浴衣",
		},
	},
	{
		Key: "jav:twintails",
		Names: map[string]string{
			"ja":      "ツインテール",
			"zh-Hans": "双马尾",
			"zh-Hant": "雙馬尾",
			"en":      "Twintails",
		},
		Aliases: []string{
			"Twintails", "Twin Tails", "Pigtails", "ツインテール", "ツインテー", "双马尾",
		},
	},
	{
		Key: "jav:blonde",
		Names: map[string]string{
			"ja":      "金髪・ブロンド",
			"zh-Hans": "金发",
			"zh-Hant": "金髮",
			"en":      "Blonde",
		},
		Aliases: []string{
			"Blonde", "Blond", "Blonde Hair", "金髪", "ブロンド", "金髪・ブロンド", "金發", "金发",
		},
	},
	{
		Key: "jav:short-hair",
		Names: map[string]string{
			"ja":      "ショートヘア",
			"zh-Hans": "短发",
			"zh-Hant": "短髮",
			"en":      "Short Hair",
		},
		Aliases: []string{
			"Short Hair", "ショートヘア", "ショートカット", "短髪", "短髮", "短发",
		},
	},
	{
		Key: "jav:high-heels",
		Names: map[string]string{
			"ja":      "ハイヒール",
			"zh-Hans": "高跟",
			"zh-Hant": "高跟",
			"en":      "High Heels",
		},
		Aliases: []string{
			"High Heels", "ハイヒール", "高跟鞋", "高跟",
		},
	},
	{
		Key: "jav:cosplay",
		Names: map[string]string{
			"ja":      "コスプレ",
			"zh-Hans": "角色扮演",
			"zh-Hant": "角色扮演",
			"en":      "Cosplay",
		},
		Aliases: []string{
			"Cosplay", "コスプレ", "コスプレ一般", "Role Play", "コス", "コスチューム", "アニコス", "サキュバス", "可愛いサンタ", "角色扮演",
			"角色扮演者", "COSPLAY服飾", "體育Cosplay", "cosplay服饰", "体育cosplay",
		},
	},
	{
		Key: "jav:maid",
		Names: map[string]string{
			"ja":      "メイド",
			"zh-Hans": "女仆",
			"zh-Hant": "女僕",
			"en":      "Maid",
		},
		Aliases: []string{
			"Maid", "メイド", "牛メイド", "女傭", "女佣", "女仆",
		},
	},
	{
		Key: "jav:amateur",
		Names: map[string]string{
			"ja":      "素人",
			"zh-Hans": "素人",
			"zh-Hant": "素人",
			"en":      "Amateur",
		},
		Aliases: []string{
			"Amateur", "Amateur Girls", "素人", "配信専用素人", "素人作品", "業餘", "业余",
		},
	},
	{
		Key: "jav:slut",
		Names: map[string]string{
			"ja":      "痴女",
			"zh-Hans": "痴女",
			"zh-Hant": "痴女",
			"en":      "Slut",
		},
		Aliases: []string{
			"Slut", "Nymphomaniac", "Nympho", "Bitch", "痴女", "淫乱", "ハード系", "スケベな淫乱淑女", "淫乱・ハード系",
			"Extreme Ero Woman", "蕩婦", "荡妇",
		},
	},
	{
		Key: "jav:married-woman",
		Names: map[string]string{
			"ja":      "人妻・主婦",
			"zh-Hans": "人妻",
			"zh-Hant": "人妻",
			"en":      "Married Woman",
		},
		Aliases: []string{
			"Married Woman", "Young Wife", "Housewife", "Wife", "人妻", "主婦", "奥様", "人妻・主婦", "若妻・幼妻", "若妻",
			"已婚婦女", "太太", "幼妻", "主妇", "已婚妇女",
		},
	},
	{
		Key: "jav:mature-woman",
		Names: map[string]string{
			"ja":      "熟女",
			"zh-Hans": "熟女",
			"zh-Hant": "熟女",
			"en":      "Mature Woman",
		},
		Aliases: []string{
			"Mature Woman", "Mature", "MILF", "Wives/Milf", "熟女", "熟女/人妻", "三十路", "四十路", "五十路",
		},
	},
	{
		Key: "jav:onee-san",
		Names: map[string]string{
			"ja":      "お姉さん",
			"zh-Hans": "御姐",
			"zh-Hant": "御姐",
			"en":      "Older Sister Type",
		},
		Aliases: []string{
			"Older Sister", "お姉さん", "姐姐", "御姐",
		},
	},
	{
		Key: "jav:office-lady",
		Names: map[string]string{
			"ja":      "OL",
			"zh-Hans": "秘书OL",
			"zh-Hant": "秘書OL",
			"en":      "Office Lady",
		},
		Aliases: []string{
			"Office Lady", "Secretary", "OL", "秘書", "キャリアウーマン", "秘书", "秘书OL",
		},
	},
	{
		Key: "jav:student",
		Names: map[string]string{
			"ja":      "女子校生",
			"zh-Hans": "学生",
			"zh-Hant": "學生",
			"en":      "Student",
		},
		Aliases: []string{
			"School Girls", "Schoolgirl", "School Girl", "Student", "College Girl", "女子校生", "女学生", "学生",
			"女子大生", "大学生", "JD", "部活・マネージャー", "Club Manager", "女大學生", "高中女生", "女學生", "其他學生", "其他学生", "女大学生",
		},
	},
	{
		Key: "jav:loli-style",
		Names: map[string]string{
			"ja":      "ロリ",
			"zh-Hans": "萝莉",
			"zh-Hant": "蘿莉",
			"en":      "Loli Style",
		},
		Aliases: []string{
			"ロリ", "蘿莉", "萝莉",
		},
	},
	{
		Key: "jav:nurse",
		Names: map[string]string{
			"ja":      "ナース",
			"zh-Hans": "护士",
			"zh-Hant": "護士",
			"en":      "Nurse",
		},
		Aliases: []string{
			"Nurse", "ナース・看護婦", "看護婦・ナース", "看護婦", "看護師", "ナース", "護士", "护士", "看护妇", "看护师",
		},
	},
	{
		Key: "jav:teacher",
		Names: map[string]string{
			"ja":      "女教師",
			"zh-Hans": "教师",
			"zh-Hant": "教師",
			"en":      "Teacher",
		},
		Aliases: []string{
			"Female Teacher", "Teacher", "女教師", "教師", "女教师", "教师",
		},
	},
	{
		Key: "jav:private-tutor",
		Names: map[string]string{
			"ja":      "家庭教師",
			"zh-Hans": "家庭教师",
			"zh-Hant": "家庭教師",
			"en":      "Private Tutor",
		},
		Aliases: []string{
			"Private Tutor", "家庭教師", "家教", "家庭教师",
		},
	},
	{
		Key: "jav:flight-attendant",
		Names: map[string]string{
			"ja":      "キャビンアテンダント",
			"zh-Hans": "空姐",
			"zh-Hant": "空姐",
			"en":      "Flight Attendant",
		},
		Aliases: []string{
			"Stewardess", "Flight Attendant", "スチュワーデス", "キャビンアテンダント", "空中小姐", "空姐",
		},
	},
	{
		Key: "jav:picking-up-girls",
		Names: map[string]string{
			"ja":      "ナンパ",
			"zh-Hans": "探花",
			"zh-Hant": "搭訕",
			"en":      "Picking Up Girls",
		},
		Aliases: []string{
			"Picking Up Girls", "Pick up", "Pickup", "ナンパ", "搭訕", "搭讪", "探花",
		},
	},
	{
		Key: "jav:gal",
		Names: map[string]string{
			"ja":      "ギャル",
			"zh-Hans": "辣妹",
			"zh-Hant": "辣妹",
			"en":      "Gal",
		},
		Aliases: []string{
			"Gal", "ギャル", "黒ギャル", "ギャル系", "辣妹",
		},
	},
	{
		Key: "jav:young-lady",
		Names: map[string]string{
			"ja":      "お嬢様・令嬢",
			"zh-Hans": "千金小姐",
			"zh-Hant": "千金小姐",
			"en":      "Young Lady",
		},
		Aliases: []string{
			"Princess & Mademoiselle", "お嬢様・令嬢", "お嬢様", "大小姐", "千金小姐",
		},
	},
	{
		Key: "jav:idol-celebrity",
		Names: map[string]string{
			"ja":      "アイドル・芸能人",
			"zh-Hans": "偶像艺人",
			"zh-Hant": "偶像藝人",
			"en":      "Idol & Celebrity",
		},
		Aliases: []string{
			"Idol & Celebrity", "Idol", "アイドル・芸能人", "アイドル", "芸能人", "グラドル", "藝人", "偶像", "艺人", "偶像艺人",
		},
	},
	{
		Key: "jav:instructor",
		Names: map[string]string{
			"ja":      "インストラクター",
			"zh-Hans": "教练",
			"zh-Hant": "教練",
			"en":      "Instructor",
		},
		Aliases: []string{
			"Instructor", "インストラクター", "教练",
		},
	},
	{
		Key: "jav:virgin-man",
		Names: map[string]string{
			"ja":      "童貞",
			"zh-Hans": "处男",
			"zh-Hant": "處男",
			"en":      "Virgin Man",
		},
		Aliases: []string{
			"童貞", "Virgin Boy", "Cherry Boy", "處男", "处男", "童贞",
		},
	},
	{
		Key: "jav:virgin",
		Names: map[string]string{
			"ja":      "処女",
			"zh-Hans": "处女设定",
			"zh-Hant": "處女設定",
			"en":      "Virgin",
		},
		Aliases: []string{
			"処女", "Virgin", "Virgin Girl", "處女", "处女", "处女设定",
		},
	},
	{
		Key: "jav:beautiful-mature-woman",
		Names: map[string]string{
			"ja":      "美熟女",
			"zh-Hans": "美熟女",
			"zh-Hant": "美熟女",
			"en":      "Beautiful Mature Woman",
		},
		Aliases: []string{
			"美熟女",
		},
	},
	{
		Key: "jav:young-mature-woman",
		Names: map[string]string{
			"ja":      "微熟女",
			"zh-Hans": "微熟女",
			"zh-Hant": "微熟女",
			"en":      "Young Mature Woman",
		},
		Aliases: []string{
			"微熟女",
		},
	},
	{
		Key: "jav:ageless-beauty",
		Names: map[string]string{
			"ja":      "美魔女",
			"zh-Hans": "美魔女",
			"zh-Hant": "美魔女",
			"en":      "Ageless Beauty",
		},
		Aliases: []string{
			"美魔女",
		},
	},
	{
		Key: "jav:pervert",
		Names: map[string]string{
			"ja":      "変態",
			"zh-Hans": "变态",
			"zh-Hant": "變態",
			"en":      "Pervert",
		},
		Aliases: []string{
			"変態", "変态", "变态",
		},
	},
	{
		Key: "jav:transgender",
		Names: map[string]string{
			"ja":      "ニューハーフ",
			"zh-Hans": "跨性别",
			"zh-Hant": "跨性別",
			"en":      "Transgender",
		},
		Aliases: []string{
			"ニューハーフ", "Transsexual", "Shemale", "變性者", "變性人", "变性人", "变性者", "跨性别",
		},
	},
	{
		Key: "jav:pregnant",
		Names: map[string]string{
			"ja":      "妊婦",
			"zh-Hans": "孕妇",
			"zh-Hant": "孕婦",
			"en":      "Pregnant",
		},
		Aliases: []string{
			"Pregnant", "妊婦", "妊婦・出産", "孕婦", "妊娠", "妊妇", "孕妇",
		},
	},
	{
		Key: "jav:black-actor",
		Names: map[string]string{
			"ja":      "黒人男優",
			"zh-Hans": "黑人",
			"zh-Hant": "黑人",
			"en":      "Black Actor",
		},
		Aliases: []string{
			"Black Guy", "Black Man", "黒人", "黒人男優", "黑人演員", "黑人演员", "黒人男优", "黑人",
		},
	},
	{
		Key: "jav:cross-dresser",
		Names: map[string]string{
			"ja":      "女装・男の娘",
			"zh-Hans": "伪娘",
			"zh-Hant": "偽娘",
			"en":      "Cross-Dresser",
		},
		Aliases: []string{
			"女装・男の娘", "Cross Dresser", "伪娘",
		},
	},
	{
		Key: "jav:shota",
		Names: map[string]string{
			"ja":      "ショタ",
			"zh-Hans": "正太",
			"zh-Hant": "正太",
			"en":      "Shota",
		},
		Aliases: []string{
			"ショタ", "S******n", "正太",
		},
	},
	{
		Key: "jav:foreign-actress",
		Names: map[string]string{
			"ja":      "白人女優",
			"zh-Hans": "外国人",
			"zh-Hant": "外國人",
			"en":      "Foreign Actress",
		},
		Aliases: []string{
			"白人女優", "Caucasian Actress", "アジア女優", "Asian Actress", "白人女优", "外国人",
		},
	},
	{
		Key: "jav:race-queen",
		Names: map[string]string{
			"ja":      "レースクィーン",
			"zh-Hans": "赛车女郎",
			"zh-Hant": "賽車女郎",
			"en":      "Race Queen",
		},
		Aliases: []string{
			"レースクィーン", "レースクイーン", "Race Queen", "賽車女郎", "赛车女郎",
		},
	},
	{
		Key: "jav:female-investigator",
		Names: map[string]string{
			"ja":      "女捜査官",
			"zh-Hans": "女搜查官",
			"zh-Hant": "女搜查官",
			"en":      "Female Investigator",
		},
		Aliases: []string{
			"女捜査官", "Female Detective", "Female Investigator", "女捜查官", "女搜查官",
		},
	},
	{
		Key: "jav:hostess",
		Names: map[string]string{
			"ja":      "キャバ嬢・風俗嬢",
			"zh-Hans": "陪酒女郎",
			"zh-Hant": "陪酒女郎",
			"en":      "Hostess",
		},
		Aliases: []string{
			"コンパニオン", "Hostess", "キャバ嬢・風俗嬢", "Club Hostess & Sex Worker", "陪酒女郎",
		},
	},
	{
		Key: "jav:sex-worker",
		Names: map[string]string{
			"ja":      "風俗嬢",
			"zh-Hans": "风俗女郎",
			"zh-Hant": "風俗女郎",
			"en":      "Sex Worker",
		},
		Aliases: []string{
			"風俗嬢", "Prostitutes", "妓女", "风俗嬢", "风俗女郎",
		},
	},
	{
		Key: "jav:exhibitionism",
		Names: map[string]string{
			"ja":      "野外・露出",
			"zh-Hans": "户外露出",
			"zh-Hant": "戶外露出",
			"en":      "Exhibitionism",
		},
		Aliases: []string{
			"Outdoor", "Outdoors", "Exhibitionism", "露出", "野外・露出", "野外露出", "户外露出",
		},
	},
	{
		Key: "jav:outdoors",
		Names: map[string]string{
			"ja":      "野外",
			"zh-Hans": "户外",
			"zh-Hant": "戶外",
			"en":      "Outdoor Setting",
		},
		Aliases: []string{
			"野外", "屋外", "海", "戶外", "户外",
		},
	},
	{
		Key: "jav:car-sex",
		Names: map[string]string{
			"ja":      "カーセックス",
			"zh-Hans": "车震",
			"zh-Hant": "車震",
			"en":      "Car Sex",
		},
		Aliases: []string{
			"Car Sex", "カーセックス", "汽車性愛", "汽车性爱", "车震",
		},
	},
	{
		Key: "jav:in-car",
		Names: map[string]string{
			"ja":      "車内",
			"zh-Hans": "车内",
			"zh-Hant": "車內",
			"en":      "In a Car",
		},
		Aliases: []string{
			"車内", "车内",
		},
	},
	{
		Key: "jav:massage",
		Names: map[string]string{
			"ja":      "マッサージ",
			"zh-Hans": "按摩",
			"zh-Hant": "按摩",
			"en":      "Massage",
		},
		Aliases: []string{
			"Massage", "Massage Parlor", "マッサージ", "エステ", "メンズエステ", "メンエス", "美容院", "按摩",
		},
	},
	{
		Key: "jav:oil-lotion",
		Names: map[string]string{
			"ja":      "ローション・オイル",
			"zh-Hans": "油压",
			"zh-Hant": "油壓",
			"en":      "Oil & Lotion",
		},
		Aliases: []string{
			"Oil", "Lotion", "オイル", "ローション・オイル", "ローション", "乳液", "油压",
		},
	},
	{
		Key: "jav:bathroom",
		Names: map[string]string{
			"ja":      "お風呂",
			"zh-Hans": "浴室",
			"zh-Hant": "浴室",
			"en":      "Bathroom",
		},
		Aliases: []string{
			"Bath", "Shower", "Bathroom", "Shower, Bathroom", "風呂", "お風呂", "シャワー", "入浴", "洗澡", "淋浴沐浴", "风吕",
			"浴室",
		},
	},
	{
		Key: "jav:school",
		Names: map[string]string{
			"ja":      "学園もの",
			"zh-Hans": "教室学校",
			"zh-Hant": "教室學校",
			"en":      "School",
		},
		Aliases: []string{
			"School", "Classroom", "学園もの", "学校", "教室", "學校作品", "学校作品", "教室学校",
		},
	},
	{
		Key: "jav:hotel",
		Names: map[string]string{
			"ja":      "ホテル",
			"zh-Hans": "酒店",
			"zh-Hant": "酒店",
			"en":      "Hotel",
		},
		Aliases: []string{
			"Hotel", "ホテル", "酒店",
		},
	},
	{
		Key: "jav:office",
		Names: map[string]string{
			"ja":      "オフィス",
			"zh-Hans": "办公室",
			"zh-Hant": "辦公室",
			"en":      "Office",
		},
		Aliases: []string{
			"Office", "オフィス", "办公室",
		},
	},
	{
		Key: "jav:adult-parlor",
		Names: map[string]string{
			"ja":      "風俗",
			"zh-Hans": "风俗店",
			"zh-Hant": "風俗店",
			"en":      "Adult Parlor",
		},
		Aliases: []string{
			"風俗", "ソープ", "Soapland", "デリヘル", "性風俗", "ヘルス・ソープ", "Soapland Girl", "性风俗", "风俗", "风俗店",
		},
	},
	{
		Key: "jav:hot-spring",
		Names: map[string]string{
			"ja":      "温泉",
			"zh-Hans": "温泉",
			"zh-Hant": "溫泉",
			"en":      "Hot Spring",
		},
		Aliases: []string{
			"Hot Spring", "温泉", "温泉・旅行", "溫泉",
		},
	},
	{
		Key: "jav:hospital",
		Names: map[string]string{
			"ja":      "病院・クリニック",
			"zh-Hans": "医院",
			"zh-Hant": "醫院",
			"en":      "Hospital & Clinic",
		},
		Aliases: []string{
			"病院・クリニック", "Hospital/Clinic", "医院",
		},
	},
	{
		Key: "jav:drinking-party",
		Names: map[string]string{
			"ja":      "飲み会・合コン",
			"zh-Hans": "酒会联谊",
			"zh-Hant": "酒會聯誼",
			"en":      "Drinking Party & Mixer",
		},
		Aliases: []string{
			"飲み会・合コン", "Drinking Party/Mixer", "酒会联谊",
		},
	},
	{
		Key: "jav:bdsm",
		Names: map[string]string{
			"ja":      "調教",
			"zh-Hans": "调教",
			"zh-Hant": "調教",
			"en":      "BDSM",
		},
		Aliases: []string{
			"Training", "BDSM", "Sadism", "Torture", "SM", "調教", "Slave", "Femsub", "Humiliation",
			"Spanking", "M女", "M-jo", "辱め", "Embarrassment", "鬼畜", "Hard Sex", "首絞め", "ソフトSM", "奴隸", "性奴",
			"凌辱", "打屁股", "奴隶", "调教",
		},
	},
	{
		Key: "jav:shame",
		Names: map[string]string{
			"ja":      "羞恥",
			"zh-Hans": "羞耻",
			"zh-Hant": "羞恥",
			"en":      "Shame",
		},
		Aliases: []string{
			"羞恥", "Shame", "羞耻",
		},
	},
	{
		Key: "jav:fantasy-scenario",
		Names: map[string]string{
			"ja":      "妄想族",
			"zh-Hans": "妄想剧情",
			"zh-Hant": "妄想劇情",
			"en":      "Fantasy Scenario",
		},
		Aliases: []string{
			"妄想族", "Daydreamers", "妄想剧情",
		},
	},
	{
		Key: "jav:bondage",
		Names: map[string]string{
			"ja":      "縛り・緊縛",
			"zh-Hans": "捆绑",
			"zh-Hant": "捆綁",
			"en":      "Bondage",
		},
		Aliases: []string{
			"Bondage", "Ropes & Ties", "Restraint", "Shibari", "Tied Up", "拘束", "縛り", "緊縛", "縛り・緊縛", "Bind",
			"手枷", "捆綁", "束縛", "龜甲捆綁", "捆绑", "束缚", "紧缚", "龟甲捆绑",
		},
	},
	{
		Key: "jav:cheating",
		Names: map[string]string{
			"ja":      "不倫",
			"zh-Hans": "出轨",
			"zh-Hant": "出軌",
			"en":      "Cheating",
		},
		Aliases: []string{
			"Cheating Wife", "Cheating", "Adultery", "不倫", "浮気", "白天出軌", "白天出轨", "出軌", "不伦", "出轨",
		},
	},
	{
		Key: "jav:ntr",
		Names: map[string]string{
			"ja":      "寝取り・寝取られ・NTR",
			"zh-Hans": "绿帽NTR",
			"zh-Hant": "綠帽NTR",
			"en":      "NTR (Cuckold)",
		},
		Aliases: []string{
			"Cuckold", "Netorare", "NTR", "寝取り", "寝取られ", "寝取り・寝取られ", "寝取り・寝取られ・NTR", "他人棒", "绿帽NTR",
		},
	},
	{
		Key: "jav:stepfamily",
		Names: map[string]string{
			"ja":      "近親相姦",
			"zh-Hans": "近亲",
			"zh-Hant": "近親",
			"en":      "Stepfamily",
		},
		Aliases: []string{
			"Incest", "近親相姦", "近親", "Stepfamily", "亂倫", "乱伦", "近亲", "近亲相奸",
		},
	},
	{
		Key: "jav:sisters",
		Names: map[string]string{
			"ja":      "姉・妹",
			"zh-Hans": "姐弟",
			"zh-Hant": "姐弟",
			"en":      "Sisters",
		},
		Aliases: []string{
			"姉・妹", "Sister", "姐弟",
		},
	},
	{
		Key: "jav:stepmom",
		Names: map[string]string{
			"ja":      "義母",
			"zh-Hans": "母子设定",
			"zh-Hant": "母子設定",
			"en":      "Stepmom",
		},
		Aliases: []string{
			"義母", "Stepmom", "义母", "母子设定",
		},
	},
	{
		Key: "jav:boss-coworker",
		Names: map[string]string{
			"ja":      "部下・同僚",
			"zh-Hans": "同事上司",
			"zh-Hant": "同事上司",
			"en":      "Boss & Coworker",
		},
		Aliases: []string{
			"女上司", "Female Boss", "部下・同僚", "Employee/Coworker", "同事上司",
		},
	},
	{
		Key: "jav:girlfriend",
		Names: map[string]string{
			"ja":      "恋愛",
			"zh-Hans": "女友",
			"zh-Hant": "女友",
			"en":      "Girlfriend",
		},
		Aliases: []string{
			"恋愛", "Love", "戀愛", "恋爱", "女友",
		},
	},
	{
		Key: "jav:childhood-friend",
		Names: map[string]string{
			"ja":      "幼なじみ",
			"zh-Hans": "青梅竹马",
			"zh-Hant": "青梅竹馬",
			"en":      "Childhood Friend",
		},
		Aliases: []string{
			"幼なじみ", "Old Playmates", "童年朋友", "青梅竹马",
		},
	},
	{
		Key: "jav:voyeur",
		Names: map[string]string{
			"ja":      "盗撮・のぞき",
			"zh-Hans": "偷拍偷窥",
			"zh-Hant": "偷拍偷窺",
			"en":      "Voyeur",
		},
		Aliases: []string{
			"Voyeur", "Hidden Camera", "盗撮・のぞき", "Peeping", "のぞき", "盗撮", "隠し撮り", "偷窺", "偷窥", "偷拍偷窥",
		},
	},
	{
		Key: "jav:forced-scenario",
		Names: map[string]string{
			"ja":      "無理矢理",
			"zh-Hans": "强制剧情",
			"zh-Hant": "強制劇情",
			"en":      "Forced Scenario",
		},
		Aliases: []string{
			"Reluctant", "無理矢理", "レイプ", "監禁", "Confinement", "強姦", "强奸", "无理矢理", "监禁", "强制剧情",
		},
	},
	{
		Key: "jav:drama",
		Names: map[string]string{
			"ja":      "ドラマ",
			"zh-Hans": "剧情",
			"zh-Hant": "劇情",
			"en":      "Drama",
		},
		Aliases: []string{
			"Drama", "ドラマ", "体験告白", "Confessional", "戲劇", "戏剧", "剧情",
		},
	},
	{
		Key: "jav:face-shown",
		Names: map[string]string{
			"ja":      "顔出し",
			"zh-Hans": "露脸",
			"zh-Hant": "露臉",
			"en":      "Face Shown",
		},
		Aliases: []string{
			"顔出し", "露脸",
		},
	},
	{
		Key: "jav:sex-education",
		Names: map[string]string{
			"ja":      "性教育",
			"zh-Hans": "性教育",
			"zh-Hant": "性教育",
			"en":      "Sex Education",
		},
		Aliases: []string{
			"性教育", "Sex Education",
		},
	},
	{
		Key: "jav:leaked",
		Names: map[string]string{
			"ja":      "流出",
			"zh-Hans": "泄密流出",
			"zh-Hant": "洩密流出",
			"en":      "Leaked",
		},
		Aliases: []string{
			"流出", "泄密流出",
		},
	},
	{
		Key: "jav:femdom",
		Names: map[string]string{
			"ja":      "女王様",
			"zh-Hans": "女性主导",
			"zh-Hant": "女性主導",
			"en":      "Femdom",
		},
		Aliases: []string{
			"Femdom", "Female Domination", "女王様", "M男", "Masochist Man", "Queen", "女王", "女性主导",
		},
	},
	{
		Key: "jav:panty-shot",
		Names: map[string]string{
			"ja":      "パンチラ",
			"zh-Hans": "走光",
			"zh-Hant": "走光",
			"en":      "Panty Shot",
		},
		Aliases: []string{
			"Panty Shot", "パンチラ", "走光",
		},
	},
	{
		Key: "jav:first-uncensored",
		Names: map[string]string{
			"ja":      "初裏",
			"zh-Hans": "初次无码",
			"zh-Hant": "初次無碼",
			"en":      "First Uncensored",
		},
		Aliases: []string{
			"初裏", "初里", "初次无码",
		},
	},
	{
		Key: "jav:debut",
		Names: map[string]string{
			"ja":      "デビュー作品",
			"zh-Hans": "初拍",
			"zh-Hant": "初拍",
			"en":      "Debut",
		},
		Aliases: []string{
			"初撮り", "初撮り娘", "デビュー作品", "Debut", "首次亮相", "初拍",
		},
	},
	{
		Key: "jav:reverse-pickup",
		Names: map[string]string{
			"ja":      "逆ナン",
			"zh-Hans": "逆搭讪",
			"zh-Hant": "逆搭訕",
			"en":      "Reverse Pickup",
		},
		Aliases: []string{
			"逆ナン", "逆ナンパ", "逆搭讪",
		},
	},
	{
		Key: "jav:molester",
		Names: map[string]string{
			"ja":      "痴漢",
			"zh-Hans": "痴汉",
			"zh-Hant": "痴漢",
			"en":      "Molester",
		},
		Aliases: []string{
			"痴漢", "Molester", "Groping", "チカン", "イタズラ", "Pranks", "電車痴漢", "电车痴汉", "痴汉",
		},
	},
	{
		Key: "jav:sports",
		Names: map[string]string{
			"ja":      "スポーツ",
			"zh-Hans": "运动",
			"zh-Hant": "運動",
			"en":      "Sports",
		},
		Aliases: []string{
			"Sports", "スポーツ", "Athlete", "アスリート", "運動", "运动",
		},
	},
	{
		Key: "jav:drunk",
		Names: map[string]string{
			"ja":      "泥酔",
			"zh-Hans": "醉酒",
			"zh-Hant": "醉酒",
			"en":      "Drunk",
		},
		Aliases: []string{
			"Drunk", "泥酔", "酔っ払い", "D***k Girl", "爛醉如泥的", "烂醉如泥的", "醉酒",
		},
	},
	{
		Key: "jav:aphrodisiac",
		Names: map[string]string{
			"ja":      "媚薬",
			"zh-Hans": "药物",
			"zh-Hant": "藥物",
			"en":      "Aphrodisiac",
		},
		Aliases: []string{
			"Aphrodisiac", "Drug", "ドラッグ", "媚薬", "Substance Use", "藥物", "药物",
		},
	},
	{
		Key: "jav:documentary",
		Names: map[string]string{
			"ja":      "ドキュメンタリー",
			"zh-Hans": "纪录片",
			"zh-Hant": "紀錄片",
			"en":      "Documentary",
		},
		Aliases: []string{
			"Documentary", "ドキュメンタリー", "紀錄片", "纪录片",
		},
	},
	{
		Key: "jav:image-video",
		Names: map[string]string{
			"ja":      "イメージビデオ",
			"zh-Hans": "写真映像",
			"zh-Hant": "寫真映像",
			"en":      "Image Video",
		},
		Aliases: []string{
			"Image Video", "イメージビデオ", "グラビア", "着エロ", "Non-nude Erotica", "寫真", "写真", "写真映像",
		},
	},
	{
		Key: "jav:censored",
		Names: map[string]string{
			"ja":      "デジモ",
			"zh-Hans": "有码",
			"zh-Hant": "有碼",
			"en":      "Censored",
		},
		Aliases: []string{
			"Digital Mosaic", "Minimal Mosaic", "Censored", "デジモ", "數位馬賽克", "数位马赛克", "有码",
		},
	},
	{
		Key: "jav:light-mosaic",
		Names: map[string]string{
			"ja":      "ギリモザ",
			"zh-Hans": "薄码",
			"zh-Hant": "薄碼",
			"en":      "Light Mosaic",
		},
		Aliases: []string{
			"ギリモザ", "薄馬賽克", "薄马赛克", "薄码",
		},
	},
	{
		Key: "jav:uncensored",
		Names: map[string]string{
			"ja":      "無修正",
			"zh-Hans": "无码",
			"zh-Hant": "無碼",
			"en":      "Uncensored",
		},
		Aliases: []string{
			"無修正", "Uncensored", "無", "モ無し", "无", "无修正", "无码",
		},
	},
	{
		Key: "jav:asmr",
		Names: map[string]string{
			"ja":      "ASMR",
			"zh-Hans": "ASMR",
			"zh-Hant": "ASMR",
			"en":      "ASMR",
		},
		Aliases: []string{
			"ASMR", "音声", "音声作品",
		},
	},
	{
		Key: "jav:vr",
		Names: map[string]string{
			"ja":      "VR",
			"zh-Hans": "VR",
			"zh-Hant": "VR",
			"en":      "VR",
		},
		Aliases: []string{
			"Virtual Reality", "VR", "VR Exclusive", "High-Quality VR", "8KVR", "VR専用",
		},
	},
	{
		Key: "jav:compilation",
		Names: map[string]string{
			"ja":      "ベスト・総集編",
			"zh-Hans": "合集",
			"zh-Hant": "合集",
			"en":      "Compilation",
		},
		Aliases: []string{
			"Compilation", "Omnibus", "Actress Best Compilation", "女優ベスト・総集編", "総集編", "ベスト・総集編", "精選綜合",
			"精选综合", "総集编", "合集",
		},
	},
	{
		Key: "jav:lolita-style",
		Names: map[string]string{
			"ja":      "ロリータ",
			"zh-Hans": "洛丽塔",
			"zh-Hant": "蘿莉塔",
			"en":      "Lolita Style",
		},
		Aliases: []string{
			"蘿莉塔", "萝莉塔", "洛丽塔",
		},
	},
	{
		Key: "jav:futanari",
		Names: map[string]string{
			"ja":      "ふたなり",
			"zh-Hans": "扶她",
			"zh-Hant": "扶她",
			"en":      "Futanari",
		},
		Aliases: []string{
			"雙性人", "Futanari", "ふたなり", "双性人", "扶她",
		},
	},
	{
		Key: "jav:leg-fetish",
		Names: map[string]string{
			"ja":      "美脚フェチ",
			"zh-Hans": "恋腿",
			"zh-Hant": "戀腿",
			"en":      "Leg Fetish",
		},
		Aliases: []string{
			"戀腿癖", "恋腿癖", "Leg Fetish", "恋腿",
		},
	},
	{
		Key: "jav:breast-fetish",
		Names: map[string]string{
			"ja":      "おっぱいフェチ",
			"zh-Hans": "恋乳",
			"zh-Hant": "戀乳",
			"en":      "Breast Fetish",
		},
		Aliases: []string{
			"戀乳癖", "Busty Fetish", "恋乳癖", "恋乳",
		},
	},
	{
		Key: "jav:tsundere",
		Names: map[string]string{
			"ja":      "ツンデレ",
			"zh-Hans": "傲娇",
			"zh-Hant": "傲嬌",
			"en":      "Tsundere",
		},
		Aliases: []string{
			"蠻橫嬌羞", "Tsundere", "ツンデレ", "蛮横娇羞", "傲娇",
		},
	},
	{
		Key: "jav:cervix",
		Names: map[string]string{
			"ja":      "子宮口",
			"zh-Hans": "宫颈",
			"zh-Hant": "宮頸",
			"en":      "Cervix",
		},
		Aliases: []string{
			"子宮頸", "Cervix", "子宫颈", "宫颈",
		},
	},
	{
		Key: "jav:mother",
		Names: map[string]string{
			"ja":      "母親",
			"zh-Hans": "母亲角色",
			"zh-Hant": "母親角色",
			"en":      "Mother",
		},
		Aliases: []string{
			"母親", "母亲", "母亲角色",
		},
	},
	{
		Key: "jav:younger-sister",
		Names: map[string]string{
			"ja":      "妹",
			"zh-Hans": "妹妹角色",
			"zh-Hant": "妹妹角色",
			"en":      "Younger Sister",
		},
		Aliases: []string{
			"妹妹", "妹妹角色",
		},
	},
	{
		Key: "jav:widow",
		Names: map[string]string{
			"ja":      "未亡人",
			"zh-Hans": "寡妇角色",
			"zh-Hant": "寡婦角色",
			"en":      "Widow",
		},
		Aliases: []string{
			"寡婦", "寡妇", "寡妇角色",
		},
	},
	{
		Key: "jav:female-doctor",
		Names: map[string]string{
			"ja":      "女医",
			"zh-Hans": "女医生",
			"zh-Hant": "女醫生",
			"en":      "Female Doctor",
		},
		Aliases: []string{
			"女醫生", "女医生",
		},
	},
	{
		Key: "jav:model",
		Names: map[string]string{
			"ja":      "モデル",
			"zh-Hans": "模特",
			"zh-Hant": "模特",
			"en":      "Model",
		},
		Aliases: []string{
			"模特兒", "模特儿", "模特",
		},
	},
	{
		Key: "jav:fighter",
		Names: map[string]string{
			"ja":      "格闘家",
			"zh-Hans": "格斗选手",
			"zh-Hant": "格鬥選手",
			"en":      "Fighter",
		},
		Aliases: []string{
			"格鬥家", "格斗家", "格斗选手",
		},
	},
	{
		Key: "jav:booth-girl",
		Names: map[string]string{
			"ja":      "キャンギャル",
			"zh-Hans": "展会女郎",
			"zh-Hant": "展會女郎",
			"en":      "Booth Girl",
		},
		Aliases: []string{
			"展場女孩", "展场女孩", "展会女郎",
		},
	},
	{
		Key: "jav:lecturer",
		Names: map[string]string{
			"ja":      "講師",
			"zh-Hans": "讲师",
			"zh-Hant": "講師",
			"en":      "Lecturer",
		},
		Aliases: []string{
			"講師", "讲师",
		},
	},
	{
		Key: "jav:waitress",
		Names: map[string]string{
			"ja":      "ウェイトレス",
			"zh-Hans": "服务员",
			"zh-Hant": "服務員",
			"en":      "Waitress",
		},
		Aliases: []string{
			"服務生", "服务生", "服务员",
		},
	},
	{
		Key: "jav:female-conductor",
		Names: map[string]string{
			"ja":      "車掌",
			"zh-Hans": "女乘务员",
			"zh-Hant": "女乘務員",
			"en":      "Female Conductor",
		},
		Aliases: []string{
			"車掌小姐", "车掌小姐", "女乘务员",
		},
	},
	{
		Key: "jav:daughter",
		Names: map[string]string{
			"ja":      "娘",
			"zh-Hans": "女儿角色",
			"zh-Hant": "女兒角色",
			"en":      "Daughter",
		},
		Aliases: []string{
			"女兒", "女儿", "女儿角色",
		},
	},
	{
		Key: "jav:princess",
		Names: map[string]string{
			"ja":      "姫",
			"zh-Hans": "公主角色",
			"zh-Hant": "公主角色",
			"en":      "Princess",
		},
		Aliases: []string{
			"公主", "公主角色",
		},
	},
	{
		Key: "jav:otaku",
		Names: map[string]string{
			"ja":      "オタク",
			"zh-Hans": "宅女宅男",
			"zh-Hant": "宅女宅男",
			"en":      "Otaku",
		},
		Aliases: []string{
			"御宅族", "宅女宅男",
		},
	},
	{
		Key: "jav:elderly-woman",
		Names: map[string]string{
			"ja":      "高齢女性",
			"zh-Hans": "老年女性角色",
			"zh-Hant": "老年女性角色",
			"en":      "Elderly Woman",
		},
		Aliases: []string{
			"老太婆", "老年女性角色",
		},
	},
	{
		Key: "jav:elderly-man",
		Names: map[string]string{
			"ja":      "高齢男性",
			"zh-Hans": "老年男性角色",
			"zh-Hant": "老年男性角色",
			"en":      "Elderly Man",
		},
		Aliases: []string{
			"老年男性", "老年男性角色",
		},
	},
	{
		Key: "jav:cheerleader",
		Names: map[string]string{
			"ja":      "チアガール",
			"zh-Hans": "啦啦队员",
			"zh-Hant": "啦啦隊員",
			"en":      "Cheerleader",
		},
		Aliases: []string{
			"拉拉隊", "拉拉队", "啦啦队员",
		},
	},
	{
		Key: "jav:adopted-daughter",
		Names: map[string]string{
			"ja":      "養女",
			"zh-Hans": "养女角色",
			"zh-Hant": "養女角色",
			"en":      "Adopted Daughter",
		},
		Aliases: []string{
			"養女", "养女", "养女角色",
		},
	},
	{
		Key: "jav:female-warrior",
		Names: map[string]string{
			"ja":      "女戦士",
			"zh-Hans": "女战士",
			"zh-Hant": "女戰士",
			"en":      "Female Warrior",
		},
		Aliases: []string{
			"女戰士", "女战士",
		},
	},
	{
		Key: "jav:kunoichi",
		Names: map[string]string{
			"ja":      "くノ一",
			"zh-Hans": "女忍者",
			"zh-Hant": "女忍者",
			"en":      "Kunoichi",
		},
		Aliases: []string{
			"女忍者",
		},
	},
	{
		Key: "jav:miniskirt-police",
		Names: map[string]string{
			"ja":      "ミニスカポリス",
			"zh-Hans": "短裙女警",
			"zh-Hant": "短裙女警",
			"en":      "Miniskirt Police",
		},
		Aliases: []string{
			"迷你裙警察", "短裙女警",
		},
	},
	{
		Key: "jav:nun",
		Names: map[string]string{
			"ja":      "シスター",
			"zh-Hans": "修女",
			"zh-Hant": "修女",
			"en":      "Nun",
		},
		Aliases: []string{
			"修女",
		},
	},
	{
		Key: "jav:announcer",
		Names: map[string]string{
			"ja":      "女子アナ",
			"zh-Hans": "播音员",
			"zh-Hant": "播音員",
			"en":      "Announcer",
		},
		Aliases: []string{
			"播音員", "播音员",
		},
	},
	{
		Key: "jav:caucasian",
		Names: map[string]string{
			"ja":      "白人",
			"zh-Hans": "白人出演",
			"zh-Hant": "白人出演",
			"en":      "Caucasian Performer",
		},
		Aliases: []string{
			"白人", "白人出演",
		},
	},
	{
		Key: "jav:couple",
		Names: map[string]string{
			"ja":      "カップル",
			"zh-Hans": "情侣",
			"zh-Hant": "情侶",
			"en":      "Couple",
		},
		Aliases: []string{
			"情侶", "情侣",
		},
	},
	{
		Key: "jav:friendship",
		Names: map[string]string{
			"ja":      "友情",
			"zh-Hans": "友情",
			"zh-Hant": "友情",
			"en":      "Friendship",
		},
		Aliases: []string{
			"友誼", "友谊", "友情",
		},
	},
	{
		Key: "jav:partner",
		Names: map[string]string{
			"ja":      "パートナー",
			"zh-Hans": "伴侣",
			"zh-Hant": "伴侶",
			"en":      "Partner",
		},
		Aliases: []string{
			"伴侶", "伴侣",
		},
	},
	{
		Key: "jav:mothers-friend",
		Names: map[string]string{
			"ja":      "母の友人",
			"zh-Hans": "母亲的朋友",
			"zh-Hant": "母親的朋友",
			"en":      "Mother's Friend",
		},
		Aliases: []string{
			"媽媽的朋友", "妈妈的朋友", "母亲的朋友",
		},
	},
	{
		Key: "jav:tanned",
		Names: map[string]string{
			"ja":      "日焼け",
			"zh-Hans": "晒黑肤色",
			"zh-Hant": "曬黑膚色",
			"en":      "Tanned Skin",
		},
		Aliases: []string{
			"曬黑", "晒黑", "晒黑肤色",
		},
	},
	{
		Key: "jav:innocent-sexy",
		Names: map[string]string{
			"ja":      "清楚エロ",
			"zh-Hans": "纯欲",
			"zh-Hant": "純欲",
			"en":      "Innocent yet Sexy",
		},
		Aliases: []string{
			"純欲", "纯欲",
		},
	},
	{
		Key: "jav:wet",
		Names: map[string]string{
			"ja":      "濡れ透け",
			"zh-Hans": "湿身",
			"zh-Hant": "濕身",
			"en":      "Wet",
		},
		Aliases: []string{
			"濕身", "濕透", "湿身", "湿透",
		},
	},
	{
		Key: "jav:sport-shorts",
		Names: map[string]string{
			"ja":      "ショートパンツ",
			"zh-Hans": "运动短裤",
			"zh-Hant": "運動短褲",
			"en":      "Sport Shorts",
		},
		Aliases: []string{
			"運動短褲", "运动短裤",
		},
	},
	{
		Key: "jav:blazer",
		Names: map[string]string{
			"ja":      "ブレザー",
			"zh-Hans": "制服外套",
			"zh-Hant": "制服外套",
			"en":      "Blazer",
		},
		Aliases: []string{
			"制服外套",
		},
	},
	{
		Key: "jav:naked-apron",
		Names: map[string]string{
			"ja":      "裸エプロン",
			"zh-Hans": "裸体围裙",
			"zh-Hant": "裸體圍裙",
			"en":      "Naked Apron",
		},
		Aliases: []string{
			"裸體圍裙", "裸体围裙",
		},
	},
	{
		Key: "jav:short-skirt",
		Names: map[string]string{
			"ja":      "スカート",
			"zh-Hans": "短裙",
			"zh-Hant": "短裙",
			"en":      "Short Skirt",
		},
		Aliases: []string{
			"短裙",
		},
	},
	{
		Key: "jav:bodysuit",
		Names: map[string]string{
			"ja":      "ボディスーツ",
			"zh-Hans": "紧身衣",
			"zh-Hant": "緊身衣",
			"en":      "Bodysuit",
		},
		Aliases: []string{
			"緊身衣", "紧身衣",
		},
	},
	{
		Key: "jav:loose-socks",
		Names: map[string]string{
			"ja":      "ルーズソックス",
			"zh-Hans": "泡泡袜",
			"zh-Hant": "泡泡襪",
			"en":      "Loose Socks",
		},
		Aliases: []string{
			"泡泡襪", "泡泡袜",
		},
	},
	{
		Key: "jav:boots",
		Names: map[string]string{
			"ja":      "ブーツ",
			"zh-Hans": "靴子",
			"zh-Hant": "靴子",
			"en":      "Boots",
		},
		Aliases: []string{
			"靴子",
		},
	},
	{
		Key: "jav:plus-size",
		Names: map[string]string{
			"ja":      "太め",
			"zh-Hans": "肥胖体型",
			"zh-Hant": "肥胖體型",
			"en":      "Plus Size",
		},
		Aliases: []string{
			"胖女人", "肥胖体型",
		},
	},
	{
		Key: "jav:muscular-build",
		Names: map[string]string{
			"ja":      "筋肉質",
			"zh-Hans": "肌肉体型",
			"zh-Hant": "肌肉體型",
			"en":      "Muscular Build",
		},
		Aliases: []string{
			"肌肉", "肌肉体型",
		},
	},
	{
		Key: "jav:no-panties",
		Names: map[string]string{
			"ja":      "ノーパン",
			"zh-Hans": "无内裤",
			"zh-Hant": "無內褲",
			"en":      "No Panties",
		},
		Aliases: []string{
			"不穿內褲", "不穿内裤", "无内裤",
		},
	},
	{
		Key: "jav:no-bra",
		Names: map[string]string{
			"ja":      "ノーブラ",
			"zh-Hans": "无胸罩",
			"zh-Hant": "無胸罩",
			"en":      "No Bra",
		},
		Aliases: []string{
			"不穿胸罩", "无胸罩",
		},
	},
	{
		Key: "jav:rolled-back-eyes",
		Names: map[string]string{
			"ja":      "白目・失神",
			"zh-Hans": "翻白眼·失神",
			"zh-Hant": "翻白眼·失神",
			"en":      "Rolled-Back Eyes",
		},
		Aliases: []string{
			"白眼失神", "翻白眼·失神",
		},
	},
	{
		Key: "jav:masked",
		Names: map[string]string{
			"ja":      "覆面・マスク",
			"zh-Hans": "蒙面",
			"zh-Hant": "蒙面",
			"en":      "Masked",
		},
		Aliases: []string{
			"蒙面・面罩", "蒙面",
		},
	},
	{
		Key: "jav:curly-hair",
		Names: map[string]string{
			"ja":      "巻き髪",
			"zh-Hans": "卷发",
			"zh-Hant": "捲髮",
			"en":      "Curly Hair",
		},
		Aliases: []string{
			"捲髮", "卷发",
		},
	},
	{
		Key: "jav:sportswear",
		Names: map[string]string{
			"ja":      "スポーツウェア",
			"zh-Hans": "运动服",
			"zh-Hant": "運動服",
			"en":      "Sportswear",
		},
		Aliases: []string{
			"運動裝", "运动装", "运动服",
		},
	},
	{
		Key: "jav:shotacon",
		Names: map[string]string{
			"ja":      "ショタコン",
			"zh-Hans": "正太控",
			"zh-Hant": "正太控",
			"en":      "Shotacon",
		},
		Aliases: []string{
			"正太控",
		},
	},
	{
		Key: "jav:dance",
		Names: map[string]string{
			"ja":      "ダンス",
			"zh-Hans": "舞蹈",
			"zh-Hant": "舞蹈",
			"en":      "Dance",
		},
		Aliases: []string{
			"跳舞", "舞蹈",
		},
	},
	{
		Key: "jav:womanizing",
		Names: map[string]string{
			"ja":      "女漁り",
			"zh-Hans": "猎艳",
			"zh-Hant": "獵豔",
			"en":      "Womanizing",
		},
		Aliases: []string{
			"獵豔", "猎艳",
		},
	},
	{
		Key: "jav:prank",
		Names: map[string]string{
			"ja":      "ドッキリ",
			"zh-Hans": "恶作剧",
			"zh-Hant": "惡作劇",
			"en":      "Prank",
		},
		Aliases: []string{
			"惡作劇", "恶作剧",
		},
	},
	{
		Key: "jav:sexual-harassment",
		Names: map[string]string{
			"ja":      "セクハラ",
			"zh-Hans": "性骚扰剧情",
			"zh-Hant": "性騷擾劇情",
			"en":      "Sexual Harassment",
		},
		Aliases: []string{
			"性騷擾", "性骚扰", "性骚扰剧情",
		},
	},
	{
		Key: "jav:brutality",
		Names: map[string]string{
			"ja":      "残虐表現",
			"zh-Hans": "残虐表现",
			"zh-Hant": "殘虐表現",
			"en":      "Brutality",
		},
		Aliases: []string{
			"殘忍畫面", "残忍画面", "残虐表现",
		},
	},
	{
		Key: "jav:tentacles",
		Names: map[string]string{
			"ja":      "触手",
			"zh-Hans": "触手",
			"zh-Hant": "觸手",
			"en":      "Tentacles",
		},
		Aliases: []string{
			"觸手", "触手",
		},
	},
	{
		Key: "jav:gender-swap",
		Names: map[string]string{
			"ja":      "女体化",
			"zh-Hans": "性转·女体化",
			"zh-Hant": "性轉·女體化",
			"en":      "Gender Swap",
		},
		Aliases: []string{
			"性轉換·女體化", "性转换·女体化", "性转·女体化",
		},
	},
	{
		Key: "jav:gay",
		Names: map[string]string{
			"ja":      "ゲイ",
			"zh-Hans": "男同",
			"zh-Hant": "男同",
			"en":      "Gay",
		},
		Aliases: []string{
			"男同性戀", "男同性恋", "男同",
		},
	},
	{
		Key: "jav:personal-experience",
		Names: map[string]string{
			"ja":      "体験談",
			"zh-Hans": "经历讲述",
			"zh-Hant": "經歷講述",
			"en":      "Personal Experience",
		},
		Aliases: []string{
			"經歷告白", "经历告白", "经历讲述",
		},
	},
	{
		Key: "jav:loli-cosplay",
		Names: map[string]string{
			"ja":      "ロリコス",
			"zh-Hans": "萝莉角色扮演",
			"zh-Hant": "蘿莉角色扮演",
			"en":      "Loli Cosplay",
		},
		Aliases: []string{
			"蘿莉角色扮演", "萝莉角色扮演",
		},
	},
	{
		Key: "jav:date",
		Names: map[string]string{
			"ja":      "デート",
			"zh-Hans": "约会",
			"zh-Hant": "約會",
			"en":      "Date",
		},
		Aliases: []string{
			"約會", "约会",
		},
	},
	{
		Key: "jav:yoga-fitness",
		Names: map[string]string{
			"ja":      "ヨガ・フィットネス",
			"zh-Hans": "瑜伽·健身",
			"zh-Hant": "瑜伽·健身",
			"en":      "Yoga & Fitness",
		},
		Aliases: []string{
			"瑜伽·健身",
		},
	},
	{
		Key: "jav:hypnosis",
		Names: map[string]string{
			"ja":      "催眠",
			"zh-Hans": "催眠剧情",
			"zh-Hant": "催眠劇情",
			"en":      "Hypnosis",
		},
		Aliases: []string{
			"催眠", "催眠剧情",
		},
	},
	{
		Key: "jav:swinging",
		Names: map[string]string{
			"ja":      "スワッピング",
			"zh-Hans": "换妻换夫",
			"zh-Hant": "換妻換夫",
			"en":      "Swinging",
		},
		Aliases: []string{
			"夫妻交換", "夫妻交换", "换妻换夫",
		},
	},
	{
		Key: "jav:variety-show",
		Names: map[string]string{
			"ja":      "バラエティ",
			"zh-Hans": "综艺",
			"zh-Hant": "綜藝",
			"en":      "Variety Show",
		},
		Aliases: []string{
			"綜藝", "综艺",
		},
	},
	{
		Key: "jav:period-drama",
		Names: map[string]string{
			"ja":      "時代劇",
			"zh-Hans": "历史剧",
			"zh-Hant": "歷史劇",
			"en":      "Period Drama",
		},
		Aliases: []string{
			"歷史劇", "历史剧",
		},
	},
	{
		Key: "jav:horror",
		Names: map[string]string{
			"ja":      "ホラー",
			"zh-Hans": "恐怖剧情",
			"zh-Hant": "恐怖劇情",
			"en":      "Horror",
		},
		Aliases: []string{
			"恐怖", "恐怖剧情",
		},
	},
	{
		Key: "jav:sci-fi",
		Names: map[string]string{
			"ja":      "SF",
			"zh-Hans": "科幻剧情",
			"zh-Hant": "科幻劇情",
			"en":      "Sci-Fi",
		},
		Aliases: []string{
			"科幻", "科幻剧情",
		},
	},
	{
		Key: "jav:parody",
		Names: map[string]string{
			"ja":      "パロディ",
			"zh-Hans": "恶搞",
			"zh-Hant": "惡搞",
			"en":      "Parody",
		},
		Aliases: []string{
			"滑稽模仿", "惡搞", "恶搞",
		},
	},
	{
		Key: "jav:adventure",
		Names: map[string]string{
			"ja":      "アドベンチャー",
			"zh-Hans": "冒险剧情",
			"zh-Hant": "冒險劇情",
			"en":      "Adventure",
		},
		Aliases: []string{
			"冒險", "冒险", "冒险剧情",
		},
	},
	{
		Key: "jav:mystery",
		Names: map[string]string{
			"ja":      "ミステリー",
			"zh-Hans": "悬疑剧情",
			"zh-Hant": "懸疑劇情",
			"en":      "Mystery",
		},
		Aliases: []string{
			"懸疑", "悬疑", "悬疑剧情",
		},
	},
	{
		Key: "jav:psychological-thriller",
		Names: map[string]string{
			"ja":      "サイコスリラー",
			"zh-Hans": "心理惊悚",
			"zh-Hant": "心理驚悚",
			"en":      "Psychological Thriller",
		},
		Aliases: []string{
			"心理驚悚", "心理惊悚",
		},
	},
	{
		Key: "jav:retro",
		Names: map[string]string{
			"ja":      "レトロ",
			"zh-Hans": "复古风格",
			"zh-Hant": "復古風格",
			"en":      "Retro",
		},
		Aliases: []string{
			"復古", "复古", "复古风格",
		},
	},
	{
		Key: "jav:nostalgic",
		Names: map[string]string{
			"ja":      "ノスタルジー",
			"zh-Hans": "怀旧风格",
			"zh-Hant": "懷舊風格",
			"en":      "Nostalgic",
		},
		Aliases: []string{
			"懷舊", "怀旧", "怀旧风格",
		},
	},
	{
		Key: "jav:climax",
		Names: map[string]string{
			"ja":      "絶頂",
			"zh-Hans": "高潮",
			"zh-Hant": "高潮",
			"en":      "Climax",
		},
		Aliases: []string{
			"絕頂高潮", "绝顶高潮", "高潮",
		},
	},
	{
		Key: "jav:drinking-pee",
		Names: map[string]string{
			"ja":      "飲尿",
			"zh-Hans": "饮尿",
			"zh-Hant": "飲尿",
			"en":      "Drinking Pee",
		},
		Aliases: []string{
			"飲尿", "饮尿",
		},
	},
	{
		Key: "jav:tickling",
		Names: map[string]string{
			"ja":      "くすぐり",
			"zh-Hans": "挠痒",
			"zh-Hant": "撓癢",
			"en":      "Tickling",
		},
		Aliases: []string{
			"搔癢", "搔痒", "挠痒",
		},
	},
	{
		Key: "jav:stripping",
		Names: map[string]string{
			"ja":      "脱衣",
			"zh-Hans": "脱衣",
			"zh-Hant": "脫衣",
			"en":      "Stripping",
		},
		Aliases: []string{
			"脫衣", "脱衣",
		},
	},
	{
		Key: "jav:catheter",
		Names: map[string]string{
			"ja":      "導尿",
			"zh-Hans": "导尿",
			"zh-Hant": "導尿",
			"en":      "Catheter",
		},
		Aliases: []string{
			"導尿", "导尿",
		},
	},
	{
		Key: "jav:ball-gag",
		Names: map[string]string{
			"ja":      "ボールギャグ",
			"zh-Hans": "口球",
			"zh-Hant": "口球",
			"en":      "Ball Gag",
		},
		Aliases: []string{
			"口球",
		},
	},
	{
		Key: "jav:jerk-off-instruction",
		Names: map[string]string{
			"ja":      "オナ指示",
			"zh-Hans": "自慰辅助",
			"zh-Hant": "自慰輔助",
			"en":      "Jerk-Off Instruction",
		},
		Aliases: []string{
			"輔助自慰", "辅助自慰", "自慰辅助",
		},
	},
	{
		Key: "jav:nose-hook",
		Names: map[string]string{
			"ja":      "鼻フック",
			"zh-Hans": "鼻钩",
			"zh-Hant": "鼻鉤",
			"en":      "Nose Hook",
		},
		Aliases: []string{
			"鼻鉤", "鼻钩",
		},
	},
	{
		Key: "jav:one-on-one",
		Names: map[string]string{
			"ja":      "1対1",
			"zh-Hans": "双人性爱",
			"zh-Hant": "雙人性愛",
			"en":      "One-on-One",
		},
		Aliases: []string{
			"1v1性交", "双人性爱",
		},
	},
	{
		Key: "jav:m-spread",
		Names: map[string]string{
			"ja":      "M字開脚",
			"zh-Hans": "M字开腿",
			"zh-Hant": "M字開腿",
			"en":      "M-Spread",
		},
		Aliases: []string{
			"M字開腿", "m字开腿",
		},
	},
	{
		Key: "jav:standing-sex",
		Names: map[string]string{
			"ja":      "立位",
			"zh-Hans": "站立性爱",
			"zh-Hant": "站立性愛",
			"en":      "Standing Sex",
		},
		Aliases: []string{
			"站立性交", "站立性爱",
		},
	},
	{
		Key: "jav:moaning",
		Names: map[string]string{
			"ja":      "喘ぎ声",
			"zh-Hans": "呻吟",
			"zh-Hant": "呻吟",
			"en":      "Moaning",
		},
		Aliases: []string{
			"浪叫", "呻吟",
		},
	},
	{
		Key: "jav:public-place",
		Names: map[string]string{
			"ja":      "公共の場",
			"zh-Hans": "公共场所",
			"zh-Hant": "公共場所",
			"en":      "Public Place",
		},
		Aliases: []string{
			"公共場所", "公共场所",
		},
	},
	{
		Key: "jav:tropical-resort",
		Names: map[string]string{
			"ja":      "南国リゾート",
			"zh-Hans": "热带度假",
			"zh-Hant": "熱帶度假",
			"en":      "Tropical Resort",
		},
		Aliases: []string{
			"南國度假地", "南国度假地", "热带度假",
		},
	},
	{
		Key: "jav:travel",
		Names: map[string]string{
			"ja":      "旅行",
			"zh-Hans": "旅行",
			"zh-Hant": "旅行",
			"en":      "Travel",
		},
		Aliases: []string{
			"旅行",
		},
	},
	{
		Key: "jav:for-women",
		Names: map[string]string{
			"ja":      "女性向け",
			"zh-Hans": "女性向",
			"zh-Hant": "女性向",
			"en":      "For Women",
		},
		Aliases: []string{
			"給女性觀眾", "给女性观众", "女性向",
		},
	},
	{
		Key: "jav:adaptation",
		Names: map[string]string{
			"ja":      "原作あり",
			"zh-Hans": "原作改编",
			"zh-Hant": "原作改編",
			"en":      "Adaptation",
		},
		Aliases: []string{
			"原作改編", "原作改编",
		},
	},
}

// notContent are the words that are dropped: picture quality, release,
// promotion, casting, catch-all buckets and praise.
var notContent = [...]string{
	"4K", "Hi-Def", "HD High Definition", "FULL HD 1080P", "iPhone/iPad Movie", "Streaming Video",
	"ハイビジョン", "フルハイビジョン(FHD)", "高画質", "Blu-ray（ブルーレイ）", "DVD", "スマホ対応", "4K撮影",
	"Exclusive Distribution", "独占配信", "Original Collaboration", "BIG Sale", "BIG Sale Part 2",
	"Sale (limited time)", "Prestige 40% Off Sale", "MOODYZ Campaign", "StaffPicks06",
	"Outlet (store That Sells Seconds, Discontinued Lines, Etc.)", "期間限定セール", "セール", "MGS限定特典映像",
	"特典映像あり", "配信専用", "MGSだけのおまけ映像付き", "Top Selling", "オリジナル動画", "超VIP", "1080p", "720p", "480p",
	"60fps", "Series", "Independent", "AV Open 2014 Heavyweight", "店長推薦作品", "Sample Video",
	"Sample Movie", "Photo Gallery", "サンプル動画", "写真集", "Editor's Choice", "Recommended", "本編なし",
	"Featured Actress", "Female Porn Star", "Famous Name", "AV女優", "単体作品", "單體作品", "单体作品", "企画",
	"Variety", "Over 4 Hours", "4時間以上作品", "16時間以上作品", "超有名S級女優", "4小時以上作品", "16小時以上作品", "各種職業",
	"おっぱい", "Gril on top 2", "All Sex", "同人ソフト オリジナル", "Sexy", "Glamour", "Model", "Couple",
	"Romantic", "Caress", "Orgasm", "JSmedia", "Hardcore Fuck", "Scream for Joy", "Fetish", "フェチ",
	"その他フェチ", "Other Fetishes", "Various Professions", "Various Worker", "職業色々", "その他", "Others",
	"Jeans", "ジーンズ", "Shorts", "短パン", "Choker", "Kawaii Fashion", "Store Clerk", "店員", "Shopping",
	"買い物", "カラコン", "ブリーフ", "縞しま", "ボディコン", "Tight Dress", "ロングヘアー", "股間に穴", "全裸", "ヌード", "着衣",
	"完全着衣", "着衣のSEX", "ゴム", "Wピース", "ピース", "着替え", "サランラップ", "トイレ", "ベッド", "試着室", "プリクラ", "引っ越し",
	"新居", "クリスマス", "個人撮影", "個撮", "オリジナル", "未公開", "限定", "独占", "VIP", "無編集", "長編", "JAPANESE", "0930",
	"むすめガチャ", "有名人", "女優", "モデル", "セックス", "SEX", "性交", "エッチ", "ハメ", "2回戦", "セクシー", "極上", "凄い",
	"気持ちいい", "超気持ちいい", "えろい", "エロ過ぎ", "ドスケベ", "恥ずかしい", "おしゃれ", "従順", "ご奉仕", "ご奉仕プレイ", "イキまくり",
	"子宮イキ", "腹イキ", "コンビネーション", "グリグリ", "テカテカ", "指一本", "擬似", "勝負", "我慢できない", "極楽天国", "征服感満載",
	"聖夜に一発", "早漏改善", "チンポ検査", "しょうなちゃん", "あいちゃん", "猫ちゃん", "KOF", "不〇火舞", "テ〇ファ", "FG○", "企畫", "韓國",
	"亞洲", "亞洲女演員", "經典", "感謝祭", "無碼流出", "無碼破解", "國外進口", "成人電影", "介紹影片", "投稿", "獨立製作", "重印版", "西洋片",
	"愛好，文化", "R-15", "HDTV", "共演", "奧斯曼株式會社", "女主角", "人氣標題", "店長推薦", "知名女優", "最新影片", "獨占影片", "精品收藏",
	"DVD已售罄", "週排名第一的作品", "2018暢銷Top100", "其他戀物癖", "正常", "其他", "16小时以上作品", "16时间以上作品",
	"2018畅销top100", "4小时以上作品", "4时间以上作品", "av女优", "个人撮影", "个撮", "亚洲", "亚洲女演员", "人气标题", "介绍影片",
	"其他恋物癖", "各种职业", "周排名第一的作品", "国外进口", "奥斯曼株式会社", "女优", "店员", "店长推荐", "店长推荐作品", "征服感満载", "従顺",
	"感谢祭", "成人电影", "拟似", "无码流出", "无码破解", "无编集", "未公开", "极上", "极楽天国", "爱好,文化", "独占影片", "独立制作",
	"知名女优", "经典", "职业色々", "胜负", "试着室", "超有名s级女优", "长编", "韩国", "高画质",
}

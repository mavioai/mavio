import MavioKit
import Testing

private func candidate(_ text: String, _ consumed: Int32) -> PinyinCandidate {
    var c = PinyinCandidate()
    c.text = text
    c.consumed = consumed
    return c
}

private func typed(_ keys: String, chinese: Bool = true) -> PinyinBuffer {
    var b = PinyinBuffer()
    for k in keys { b.type(String(k), chinese: chinese) }
    return b
}

@Test func lettersArePinyinInChineseMode() {
    let b = typed("nihao")
    #expect(b.query == "")
    #expect(b.pinyin == "nihao")
    #expect(b.pending)
    let letters = typed("nihao", chinese: false)
    #expect(letters.query == "nihao")
    #expect(!letters.pending)
}

@Test func pickingReplacesTheConsumedPinyin() {
    var b = typed("nihao")
    let choose1 = b.choose(candidate("你", 2))
    #expect(choose1)
    #expect(b.query == "你")
    #expect(b.pinyin == "hao")
    let choose2 = b.choose(candidate("好", 3))
    #expect(!choose2)
    #expect(b.query == "你好")
    #expect(!b.pending)
}

@Test func pickingConsumesAtLeastOneLetterAndAtMostThePinyin() {
    var b = typed("ab")
    b.choose(candidate("x", 0))
    #expect(b.pinyin == "b")
    b.choose(candidate("y", 9))
    #expect(b.query == "xy")
    #expect(b.pinyin == "")
}

@Test func deleteRemovesPinyinFirst() {
    var b = PinyinBuffer(query: "电影")
    b.type("n", chinese: true)
    b.type("i", chinese: true)
    b.erase()
    #expect(b.pinyin == "n")
    #expect(b.query == "电影")
    b.erase()
    b.erase()
    #expect(b.pinyin == "")
    #expect(b.query == "电")
}

@Test func spacePicksTheFirstCandidate() {
    var b = typed("nihao")
    b.space([candidate("你好", 5), candidate("你", 2)])
    #expect(b.query == "你好")
    #expect(!b.pending)
    b.space([])
    #expect(b.query == "你好 ")
    var none = typed("xyz")
    none.space([])
    #expect(none.query == "xyz")
    #expect(!none.pending)
}

@Test func digitsAndCommittingTypeThePinyinAsTyped() {
    var b = typed("abc")
    b.type("1", chinese: true)
    #expect(b.query == "abc1")
    #expect(!b.pending)
    b.type("d", chinese: true)
    b.commit()
    #expect(b.query == "abc1d")
}

@Test func clearClearsBoth() {
    var b = PinyinBuffer(query: "x")
    b.type("n", chinese: true)
    b.clear()
    #expect(b == PinyinBuffer())
}

@Test func candidatesOfAnAnswerApplyToItsInput() {
    let answer = PinyinAnswer(input: "nih", candidates: [candidate("你好", 3), candidate("你", 2), candidate("n", 1)])
    let cases: [(input: String, want: [String])] = [
        ("nih", ["你好", "你", "n"]),
        // Typed on: the last answer shows while the new one is asked.
        ("niha", ["你好", "你", "n"]),
        // Deleted: those consuming no more than is left.
        ("ni", ["你", "n"]),
        ("x", []),
        ("", []),
    ]
    for c in cases {
        let got = Pinyin.candidates(for: c.input, in: answer).map(\.text)
        #expect(got == c.want, "input \(c.input): got = \(got), want = \(c.want)")
    }
    #expect(Pinyin.candidates(for: "ni", in: nil).isEmpty)
}

@Test func convertible() {
    #expect(Pinyin.convertible("ni'hao"))
    #expect(!Pinyin.convertible(""))
    #expect(!Pinyin.convertible("ni1"))
    #expect(!Pinyin.convertible("Ni"))
}

@Test func theLatestAnswerWins() {
    var c = PinyinConversion()
    let ask1 = c.ask("n")
    #expect(ask1 == "n")
    let ask2 = c.ask("n")
    #expect(ask2 == nil)
    let ask3 = c.ask("ni")
    #expect(ask3 == "ni")
    // An older answer arriving late is not shown.
    let answered1 = c.answered("n", [candidate("你", 1)])
    #expect(!answered1)
    #expect(c.candidates(for: "ni").isEmpty)
    let answered2 = c.answered("ni", [candidate("你", 2)])
    #expect(answered2)
    #expect(c.candidates(for: "ni").map(\.text) == ["你"])
    // The old candidates show while a newer request is pending.
    let ask4 = c.ask("nih")
    #expect(ask4 == "nih")
    #expect(c.candidates(for: "nih").map(\.text) == ["你"])
    // Failing hides them.
    let failed1 = c.failed("nih")
    #expect(failed1)
    #expect(c.candidates(for: "nih").isEmpty)
    // An input answered before is taken at once.
    let ask5 = c.ask("n")
    #expect(ask5 == nil)
    #expect(c.candidates(for: "n").map(\.text) == ["你"])
}

@Test func onlyTheStartOfLongPinyinIsAsked() {
    var c = PinyinConversion()
    let long = String(repeating: "a", count: 70)
    let asked = c.ask(long)
    #expect(asked?.count == Pinyin.maxLength)
}

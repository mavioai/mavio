// Pinyin on the television's on-screen search keyboard (docs/tv.md §6.4),
// as the web UI's (libs/client-ts/src/pinyin.ts) and the desktop app's: in
// its Chinese mode the letters typed are pinyin, pending after the query,
// which a server converts into Chinese candidates, its own library's titles
// first.

/// A candidate a server converts pinyin into.
public typealias PinyinCandidate = Mavio_Library_V1_PinyinCandidate

/// The rules of pinyin on the on-screen keyboard.
public enum Pinyin {
    /// How long the pinyin rests before it is converted.
    public static let delay: Duration = .milliseconds(100)
    /// The most pinyin a server converts at once.
    public static let maxLength = 64

    /// Whether a server converts input: letters and apostrophes alone.
    public static func convertible(_ input: String) -> Bool {
        !input.isEmpty && input.allSatisfy { ("a"..."z").contains($0) || $0 == "'" }
    }

    /// The candidates of an answer that convert the start of input: all of
    /// them when it answered input or a start of it, as the pinyin is typed
    /// on; when it answered a longer input that input starts, as letters are
    /// deleted, those that consume no more than input has; none otherwise.
    public static func candidates(for input: String, in answer: PinyinAnswer?) -> [PinyinCandidate] {
        guard let answer, !input.isEmpty, !answer.input.isEmpty else { return [] }
        if input.hasPrefix(answer.input) { return answer.candidates }
        if answer.input.hasPrefix(input) {
            return answer.candidates.filter { $0.consumed > 0 && Int($0.consumed) <= input.count }
        }
        return []
    }
}

/// A server's candidates for some pinyin.
public struct PinyinAnswer: Sendable, Equatable {
    /// The pinyin converted.
    public var input: String
    /// Its candidates, best first.
    public var candidates: [PinyinCandidate]

    /// The candidates of input.
    public init(input: String, candidates: [PinyinCandidate]) {
        self.input = input
        self.candidates = candidates
    }
}

/// The query typed on the on-screen keyboard and, in its Chinese mode, the
/// pinyin pending after it, not yet part of the query.
public struct PinyinBuffer: Sendable, Equatable {
    /// The committed query.
    public var query: String
    /// The pinyin typed and not yet converted.
    public private(set) var pinyin = ""

    /// A buffer of query, with no pinyin pending.
    public init(query: String = "") {
        self.query = query
    }

    /// Whether pinyin is pending.
    public var pending: Bool { !pinyin.isEmpty }

    /// Types the key k of the keyboard: in the Chinese mode a letter goes
    /// into the pending pinyin; anything else, as a digit, commits the
    /// pinyin as typed first.
    public mutating func type(_ k: String, chinese: Bool) {
        if chinese, k.count == 1, let c = k.first, ("a"..."z").contains(c) {
            pinyin += k
            return
        }
        commit()
        query += k
    }

    /// The keyboard's Delete: the pinyin's last letter while any is
    /// pending, else the query's last character.
    public mutating func erase() {
        if pending {
            pinyin.removeLast()
        } else if !query.isEmpty {
            query.removeLast()
        }
    }

    /// The keyboard's Space: while pinyin is pending, it picks the first of
    /// candidates, or commits the pinyin as typed without one; else it
    /// types a space.
    public mutating func space(_ candidates: [PinyinCandidate]) {
        if !pending {
            query += " "
        } else if let first = candidates.first {
            choose(first)
        } else {
            commit()
        }
    }

    /// The keyboard's Clear: the pinyin and the query both.
    public mutating func clear() {
        query = ""
        pinyin = ""
    }

    /// Puts the pending pinyin into the query as typed: switching to
    /// letters, typing a digit, or typing on a computer's keyboard.
    public mutating func commit() {
        query += pinyin
        pinyin = ""
    }

    /// Drops the pending pinyin, as leaving the page does.
    public mutating func dropPinyin() {
        pinyin = ""
    }

    /// Puts candidate c into the query in place of the pinyin it consumes,
    /// and an apostrophe following it, and returns whether pinyin remains.
    @discardableResult
    public mutating func choose(_ c: PinyinCandidate) -> Bool {
        let n = min(max(Int(c.consumed), 1), pinyin.count)
        query += c.text
        var rest = pinyin.dropFirst(n)
        if rest.first == "'" { rest = rest.dropFirst() }
        pinyin = String(rest)
        return pending
    }
}

/// What a server answered for the pending pinyin: the answer shown is the
/// one to the latest input asked, the last one kept while a newer is
/// pending, and none once the latest fails.
public struct PinyinConversion: Sendable {
    /// The latest input asked.
    public private(set) var asked = ""
    /// The latest answer accepted.
    public private(set) var answer: PinyinAnswer?
    private var didFail = false
    private var cache: [String: [PinyinCandidate]] = [:]

    /// No answer yet.
    public init() {}

    /// The input a server converts of pinyin: its start, at most
    /// Pinyin.maxLength long.
    public static func input(of pinyin: String) -> String {
        String(pinyin.prefix(Pinyin.maxLength))
    }

    /// Asks for pinyin, returning the input to convert, or nil when there
    /// is nothing new to ask a server: the same input as the latest asked,
    /// nothing convertible, or an input answered before, which is taken at
    /// once.
    public mutating func ask(_ pinyin: String) -> String? {
        let input = Self.input(of: pinyin)
        guard input != asked else { return nil }
        asked = input
        didFail = false
        if let known = cache[input] {
            answer = PinyinAnswer(input: input, candidates: known)
            return nil
        }
        return Pinyin.convertible(input) ? input : nil
    }

    /// Takes a server's candidates of input, when it is still the latest
    /// asked, returning whether it was.
    @discardableResult
    public mutating func answered(_ input: String, _ candidates: [PinyinCandidate]) -> Bool {
        if cache.count >= 64 { cache = [:] }
        cache[input] = candidates
        guard input == asked else { return false }
        answer = PinyinAnswer(input: input, candidates: candidates)
        didFail = false
        return true
    }

    /// Notes that a server failed to convert input, which hides the
    /// candidates when it is still the latest asked; returns whether it was.
    @discardableResult
    public mutating func failed(_ input: String) -> Bool {
        guard input == asked else { return false }
        didFail = true
        return true
    }

    /// The candidates of the pending pinyin, best first.
    public func candidates(for pinyin: String) -> [PinyinCandidate] {
        didFail ? [] : Pinyin.candidates(for: Self.input(of: pinyin), in: answer)
    }
}

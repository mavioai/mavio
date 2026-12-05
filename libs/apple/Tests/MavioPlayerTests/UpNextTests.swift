import MavioPlayer
import Testing

/// The card of the next episode's timing, as the web UI's.
struct UpNextTests {
    @Test func fromTheCredits() {
        let up = UpNext(duration: 1500, credits: 1400)
        #expect(up.showsAt == 1400)
        #expect(up.startsAt == 1415)
        #expect(!up.shows(at: 1399))
        #expect(up.shows(at: 1400))
        #expect(!up.starts(at: 1414))
        #expect(up.starts(at: 1415))
        #expect(up.seconds(at: 1400) == 15)
        #expect(up.seconds(at: 1414.2) == 1)
    }

    @Test func creditsAtTheEndCountToTheEnd() {
        let up = UpNext(duration: 1500, credits: 1490)
        #expect(up.startsAt == 1500)
        #expect(!up.starts(at: 1499))
        #expect(up.seconds(at: 1490) == 10)
    }

    @Test func withoutCredits() {
        let up = UpNext(duration: 1500, credits: nil)
        #expect(up.showsAt == 1475)
        #expect(up.startsAt == 1500)
        #expect(up.shows(at: 1475))
        #expect(!up.shows(at: 1500))
        #expect(!up.starts(at: 1499))
        #expect(up.seconds(at: 1475) == 25)
    }

    @Test func creditsPastTheEndAreIgnored() {
        let up = UpNext(duration: 1500, credits: 1600)
        #expect(up.showsAt == 1475)
    }

    @Test func shortItemsShowNoCard() {
        let up = UpNext(duration: 90, credits: nil)
        #expect(!up.shows(at: 89))
        #expect(!UpNext(duration: 0, credits: nil).shows(at: 0))
    }
}

import MavioKit
import MavioUI
import SwiftUI

/// Search across the servers (docs/tv.md §6.4) with the system's keyboard:
/// each server's results in rows by kind (movies, series, episodes, the
/// rest), every card of a row of one shape, then its people; the titles
/// the server that discovers finds after every server's, only those with a
/// poster that enough people know. The search runs as the query is typed,
/// after a pause of 300 ms, and new results start at their rows' start.
struct SearchView: View {
    @Environment(AppModel.self) private var model
    @Environment(Discovery.self) private var discovery
    @Environment(Router.self) private var router
    @Environment(\.theme) private var theme
    @State private var query = ""
    @State private var results: [SearchResults]?
    /// The titles found to discover, nil while they are being searched.
    @State private var titles: [DiscoveredTitle]?
    /// The query the results shown are of, which names their rows, so that
    /// new results are drawn anew rather than where the last ones scrolled.
    @State private var searched = ""

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: MavioSpacing.s48) {
                if let results {
                    let offered = (titles ?? []).filter(\.offeredOnTelevision)
                    if results.allSatisfy({ $0.cards.isEmpty && $0.people.isEmpty }), titles != nil, offered.isEmpty {
                        StatusView(icon: "search", title: MavioStrings.searchNoResults)
                    }
                    let several = results.count > 1
                    ForEach(results, id: \.serverId) { result in
                        serverRows(result, several: several)
                    }
                    if let server = discovery.server, !offered.isEmpty {
                        CardRow(title: MavioStrings.searchDiscover) {
                            ForEach(offered, id: \.key) {
                                DiscoveredTitleLink(serverId: server.id, title: $0, width: theme.layout.poster)
                            }
                        }
                    }
                }
            }
            .id(searched)
            .padding(.bottom, 120)
        }
        .searchable(text: $query, prompt: MavioStrings.searchPlaceholder)
        // What the assistant searches for.
        .onChange(of: router.searchQuery, initial: true) { _, asked in
            guard !asked.isEmpty else { return }
            query = asked
            router.searchQuery = ""
        }
        .task(id: query) {
            let q = query.trimmingCharacters(in: .whitespaces)
            guard !q.isEmpty else {
                results = nil
                titles = nil
                searched = ""
                return
            }
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            async let found = try? await model.client.search(query: q)
            async let discovered = searchTitles(q)
            let (servers, titles) = await (found, discovered)
            guard !Task.isCancelled, let servers else { return }
            self.titles = titles
            results = servers
            searched = q
        }
    }

    /// A server's rows: one of each kind it found, then its people, named
    /// by the server when there are several.
    @ViewBuilder private func serverRows(_ result: SearchResults, several: Bool) -> some View {
        ForEach(SearchKind.rows(result.cards), id: \.kind) { row in
            let wide = row.kind.wide
            CardRow(title: row.kind.title(server: result.serverName, several: several)) {
                ForEach(row.cards, id: \.self) {
                    CardLink(card: $0, wide: wide, width: wide ? theme.layout.thumbnail : theme.layout.poster)
                }
            }
        }
        if !result.people.isEmpty {
            CardRow(
                title: several ? MavioStrings.searchPeopleOn(server: result.serverName) : MavioStrings.searchPeople
            ) {
                ForEach(result.people, id: \.personId) { person in
                    NavigationLink(value: Route.person(serverId: result.serverId, personId: person.personId)) {
                        TVPersonCard(
                            name: person.name, photo: person.photo?.url,
                            role: MavioStrings.libraryItemCount(count: Int(person.itemCount)))
                    }
                    .buttonStyle(PersonButtonStyle())
                }
            }
        }
    }

    /// Asks the server that discovers for titles of the query: none when no
    /// server discovers or it cannot answer.
    private func searchTitles(_ q: String) async -> [DiscoveredTitle] {
        guard let server = discovery.server else { return [] }
        var request = Mavio_Acquisition_V1_SearchTitlesRequest()
        request.query = q
        request.language = discoverLanguage
        let response = try? await model.call(
            server, Procedure.discover("SearchTitles"), request, as: Mavio_Acquisition_V1_SearchTitlesResponse.self)
        var seen = Set<String>()
        return (response?.titles ?? []).filter { seen.insert($0.key).inserted }
    }
}

import MavioKit
import MavioUI
import SwiftUI

/// Search across the servers (docs/tv.md §6.4) with the system's keyboard:
/// the results by server in grids, its people after its items, the search running as the query is
/// typed, after a pause of 300 ms.
struct SearchView: View {
    @Environment(AppModel.self) private var model
    @Environment(Router.self) private var router
    @Environment(\.theme) private var theme
    @State private var query = ""
    @State private var results: [SearchResults]?

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: MavioSpacing.s48) {
                if let results {
                    if results.allSatisfy({ $0.cards.isEmpty && $0.people.isEmpty }) {
                        StatusView(icon: "search", title: MavioStrings.searchNoResults)
                    }
                    let several = results.count > 1
                    ForEach(results, id: \.serverId) { result in
                        if !result.cards.isEmpty {
                            VStack(alignment: .leading, spacing: MavioSpacing.s16) {
                                if several {
                                    heading(result.serverName)
                                }
                                LazyVGrid(
                                    columns: [
                                        GridItem(.adaptive(minimum: theme.layout.poster), spacing: theme.layout.gutter)
                                    ],
                                    spacing: MavioSpacing.s48
                                ) {
                                    ForEach(result.cards, id: \.self) { CardLink(card: $0, wide: false) }
                                }
                            }
                        }
                        if !result.people.isEmpty {
                            VStack(alignment: .leading, spacing: MavioSpacing.s16) {
                                heading(
                                    several
                                        ? MavioStrings.searchPeopleOn(server: result.serverName)
                                        : MavioStrings.searchPeople)
                                LazyVGrid(
                                    columns: [GridItem(.adaptive(minimum: 168), spacing: theme.layout.gutter)],
                                    spacing: MavioSpacing.s48
                                ) {
                                    ForEach(result.people, id: \.personId) { person in
                                        NavigationLink(
                                            value: Route.person(serverId: result.serverId, personId: person.personId)
                                        ) {
                                            TVPersonCard(
                                                name: person.name, photo: person.photo?.url,
                                                role: MavioStrings.libraryItemCount(count: Int(person.itemCount)))
                                        }
                                        .buttonStyle(PersonButtonStyle())
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .padding(.horizontal, theme.layout.margin)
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
                return
            }
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled, let found = try? await model.client.search(query: q), !Task.isCancelled else {
                return
            }
            results = found
        }
    }

    private func heading(_ title: String) -> some View {
        Text(title).type(theme.type.title3).foregroundStyle(theme.colors.textPrimary)
    }
}

import MavioDesign
import SwiftUI

/// A choice of several languages in order of preference, as the web UI's
/// language selects (docs/clients.md §6.3): its row names them, and opens a
/// page of the languages, holding what is typed, where choosing one adds it
/// last or takes it away; the first choice, none, clears them.
public struct LanguagesPicker: View {
    private let title: String
    private let none: String
    private let options: [(code: String, name: String)]
    @Binding private var chosen: [String]

    /// A picker titled title, none naming the empty choice, of options by
    /// their codes and names.
    public init(
        _ title: String, none: String, options: [(code: String, name: String)], chosen: Binding<[String]>
    ) {
        self.title = title
        self.none = none
        self.options = options
        _chosen = chosen
    }

    /// The names of codes in order, or none when there are none.
    public static func summary(
        _ codes: [String], options: [(code: String, name: String)], none: String
    ) -> String {
        codes.isEmpty
            ? none
            : codes.map { code in options.first { $0.code == code }?.name ?? code }.joined(separator: ", ")
    }

    /// The picker's row.
    public var body: some View {
        NavigationLink {
            LanguagesList(title: title, none: none, options: options, chosen: $chosen)
        } label: {
            LabeledContent {
                Text(Self.summary(chosen, options: options, none: none)).lineLimit(1)
            } label: {
                Text(title)
            }
        }
    }
}

/// The languages of a languages picker, each chosen one numbered by its
/// place, filtered by what is typed.
private struct LanguagesList: View {
    let title: String
    let none: String
    let options: [(code: String, name: String)]
    @Binding var chosen: [String]
    @State private var query = ""
    @Environment(\.theme) private var theme

    var body: some View {
        let q = query.trimmingCharacters(in: .whitespaces)
        // The codes chosen that the list lacks keep a row of their own.
        let known = Set(options.map(\.code))
        let all = chosen.filter { !known.contains($0) }.map { (code: $0, name: $0) } + options
        let shown = all.filter {
            q.isEmpty || $0.name.range(of: q, options: [.caseInsensitive, .diacriticInsensitive]) != nil
                || $0.code.caseInsensitiveCompare(q) == .orderedSame
        }
        List {
            if q.isEmpty {
                Section {
                    row(none, mark: chosen.isEmpty ? "checkmark" : nil) { chosen = [] }
                } footer: {
                    Text(MavioStrings.settingsLanguagesOrderHint)
                }
            }
            Section {
                ForEach(shown, id: \.code) { o in
                    let place = chosen.firstIndex(of: o.code)
                    row(o.name, mark: place.map { "\($0 + 1).circle.fill" }) {
                        if let place { chosen.remove(at: place) } else { chosen.append(o.code) }
                    }
                }
                if shown.isEmpty {
                    Text(MavioStrings.schemaNoMatches).foregroundStyle(theme.colors.textSecondary)
                }
            }
        }
        #if os(iOS)
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always))
        #else
            .searchable(text: $query)
        #endif
        .navigationTitle(title)
        .inlineTitle()
    }

    private func row(_ name: String, mark: String?, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack {
                Text(name).foregroundStyle(theme.colors.textPrimary)
                Spacer()
                if let mark { Image(systemName: mark).foregroundStyle(theme.colors.accentText) }
            }
        }
        .accessibilityAddTraits(mark != nil ? .isSelected : [])
    }
}

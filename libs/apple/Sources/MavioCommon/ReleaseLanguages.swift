import Foundation
import MavioDesign

/// The languages releases are parsed into. The server names them by their
/// English names, as libs/release does; the apps show them in the user's
/// language.
public enum ReleaseLanguages {
    /// The BCP 47 tag of each language, by its English name.
    private static let codes: [String: String] = [
        "English": "en", "French": "fr", "Spanish": "es", "German": "de", "Italian": "it", "Danish": "da",
        "Dutch": "nl", "Japanese": "ja", "Icelandic": "is", "Chinese": "zh", "Russian": "ru", "Polish": "pl",
        "Vietnamese": "vi", "Swedish": "sv", "Norwegian": "no", "Finnish": "fi", "Turkish": "tr", "Portuguese": "pt",
        "Flemish": "nl-BE", "Greek": "el", "Korean": "ko", "Hungarian": "hu", "Hebrew": "he", "Lithuanian": "lt",
        "Czech": "cs", "Arabic": "ar", "Hindi": "hi", "Bulgarian": "bg", "Malayalam": "ml", "Ukrainian": "uk",
        "Slovak": "sk", "Thai": "th", "Portuguese (Brazil)": "pt-BR", "Spanish (Latino)": "es-419", "Romanian": "ro",
        "Latvian": "lv", "Persian": "fa", "Catalan": "ca", "Croatian": "hr", "Serbian": "sr", "Bosnian": "bs",
        "Estonian": "et", "Tamil": "ta", "Indonesian": "id", "Macedonian": "mk", "Slovenian": "sl", "Bengali": "bn",
        "Telugu": "te", "Kannada": "kn", "Albanian": "sq", "Afrikaans": "af", "Marathi": "mr", "Tagalog": "tl",
        "Urdu": "ur", "Romansh": "rm", "Mongolian": "mn", "Georgian": "ka",
    ]

    /// The languages releases are parsed into, by their English names, in
    /// the order libs/release lists them.
    public static let all = [
        "English", "French", "Spanish", "German", "Italian", "Danish", "Dutch", "Japanese", "Icelandic", "Chinese",
        "Russian", "Polish", "Vietnamese", "Swedish", "Norwegian", "Finnish", "Turkish", "Portuguese", "Flemish",
        "Greek", "Korean", "Hungarian", "Hebrew", "Lithuanian", "Czech", "Arabic", "Hindi", "Bulgarian", "Malayalam",
        "Ukrainian", "Slovak", "Thai", "Portuguese (Brazil)", "Spanish (Latino)", "Romanian", "Latvian", "Persian",
        "Catalan", "Croatian", "Serbian", "Bosnian", "Estonian", "Tamil", "Indonesian", "Macedonian", "Slovenian",
        "Bengali", "Telugu", "Kannada", "Albanian", "Afrikaans", "Marathi", "Tagalog", "Urdu", "Romansh", "Mongolian",
        "Georgian",
    ]

    /// The name in the user's language of a release language the server
    /// names in English; the English name for one the table lacks.
    public static func name(_ english: String) -> String {
        switch english {
        case "Unknown": return MavioStrings.acquisitionLanguageUnknown
        case "Original": return MavioStrings.acquisitionLanguageOriginal
        case "Any": return MavioStrings.acquisitionLanguageAny
        default:
            guard let code = codes[english] else { return english }
            return Locale.current.localizedString(forIdentifier: code) ?? english
        }
    }

    /// The names in the user's language of release languages, joined.
    public static func list(_ names: [String]) -> String {
        names.map(name).joined(separator: ", ")
    }
}

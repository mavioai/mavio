//! A server's genres, which name an item's genres in the app's language as
//! the web UI's do: the server names each genre in the language the call
//! asks for, and an item carries the keys of its genres besides the words
//! scraped.

use std::collections::{HashMap, HashSet};
use std::sync::{Arc, RwLock};
use std::time::{Duration, SystemTime};

use mavio_api::proto::mavio::library::v1::{Genre, ListGenresResponse};

use crate::language;

/// How long a server's genres are used before they are fetched again, as
/// an administrator may rename them.
const FRESH: Duration = Duration::from_secs(10 * 60);

/// A server's genres by key, named in the languages the app asked for.
#[derive(Debug)]
pub(crate) struct Vocabulary {
    by_key: HashMap<String, Genre>,
    /// The `Accept-Language` they were named for.
    language: Option<String>,
    /// When the server named them.
    at: SystemTime,
}

impl Vocabulary {
    /// The genres of a server's answer, named for language at at.
    pub(crate) fn new(r: &ListGenresResponse, language: Option<String>, at: SystemTime) -> Self {
        Vocabulary {
            by_key: r
                .genres
                .iter()
                .filter_map(|g| Some((g.key.clone()?, g.clone())))
                .collect(),
            language,
            at,
        }
    }
}

/// The genres of one server, shared by the clones of its connection;
/// empty until they are loaded.
#[derive(Clone, Default)]
pub(crate) struct Slot(Arc<RwLock<Option<Arc<Vocabulary>>>>);

impl Slot {
    /// The genres kept, when they are named in the app's languages.
    pub(crate) fn get(&self) -> Option<Arc<Vocabulary>> {
        let v = self.0.read().unwrap_or_else(|e| e.into_inner()).clone()?;
        (v.language == language::current()).then_some(v)
    }

    /// Whether the genres kept are named in the app's languages and recent
    /// enough not to fetch again.
    pub(crate) fn fresh(&self) -> bool {
        self.get()
            .is_some_and(|v| v.at.elapsed().is_ok_and(|age| age < FRESH))
    }

    /// Keeps genres.
    pub(crate) fn set(&self, v: Vocabulary) {
        *self.0.write().unwrap_or_else(|e| e.into_inner()) = Some(Arc::new(v));
    }
}

/// A genre of an item as the app shows it.
#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Named {
    /// Its name in the app's language, else the word scraped.
    pub name: String,
    /// The word scraped that its library filters by; the name itself when
    /// the item has none of the genre's words.
    pub value: String,
}

/// An item's genres as the app shows them, as the web UI's `genresOf`: the
/// names of its genres whose keys the vocabulary names, each with the word
/// scraped that matches one of the genre's names or aliases, then the
/// words scraped that none of them matched.
pub(crate) fn named(
    genres: &[String],
    keys: &[String],
    vocabulary: Option<&Vocabulary>,
) -> Vec<Named> {
    let mut out: Vec<Named> = keys
        .iter()
        .filter_map(|k| {
            let g = vocabulary?.by_key.get(k)?;
            let name = g.name.clone().filter(|n| !n.is_empty())?;
            let known: HashSet<String> = g
                .names
                .values()
                .chain(&g.aliases)
                .map(|n| n.to_lowercase())
                .collect();
            let value = genres
                .iter()
                .find(|r| known.contains(&r.to_lowercase()))
                .cloned()
                .unwrap_or_else(|| name.clone());
            Some(Named { name, value })
        })
        .collect();
    let rest: Vec<Named> = genres
        .iter()
        .filter(|r| !out.iter().any(|n| &n.value == *r))
        .map(|r| Named {
            name: r.clone(),
            value: r.clone(),
        })
        .collect();
    out.extend(rest);
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn action() -> ListGenresResponse {
        ListGenresResponse {
            genres: vec![Genre {
                key: Some("tmdb:28".into()),
                name: Some("动作".into()),
                names: [
                    ("en".to_owned(), "Action".to_owned()),
                    ("zh-Hans".to_owned(), "动作".to_owned()),
                ]
                .into_iter()
                .collect(),
                ..Default::default()
            }],
            ..Default::default()
        }
    }

    #[test]
    fn named_as_the_web_ui() {
        let s = |v: &[&str]| v.iter().map(|s| s.to_string()).collect::<Vec<_>>();
        let n = |name: &str, value: &str| Named {
            name: name.into(),
            value: value.into(),
        };
        let vocabulary = Vocabulary::new(&action(), None, SystemTime::now());
        let cases = [
            (
                "no vocabulary",
                s(&["Action"]),
                s(&["tmdb:28"]),
                None,
                vec![n("Action", "Action")],
            ),
            (
                "named, then the rest as scraped",
                s(&["action", "Science Fiction"]),
                s(&["tmdb:28"]),
                Some(&vocabulary),
                vec![n("动作", "action"), n("Science Fiction", "Science Fiction")],
            ),
            (
                "a key without a scraped name",
                s(&[]),
                s(&["tmdb:28"]),
                Some(&vocabulary),
                vec![n("动作", "动作")],
            ),
            (
                "an unknown key",
                s(&["Drama"]),
                s(&["tmdb:18"]),
                Some(&vocabulary),
                vec![n("Drama", "Drama")],
            ),
        ];
        for (name, genres, keys, vocabulary, want) in cases {
            let got = named(&genres, &keys, vocabulary);
            assert_eq!(got, want, "{name}: got = {got:?}, want = {want:?}");
        }
    }

    #[test]
    fn slot_keeps_genres_of_the_app_languages() {
        let slot = Slot::default();
        assert!(
            slot.get().is_none(),
            "got = some, want = none before loading"
        );
        slot.set(Vocabulary::new(
            &action(),
            language::current(),
            SystemTime::now(),
        ));
        assert!(slot.fresh(), "got = stale, want = fresh");
        slot.set(Vocabulary::new(
            &action(),
            Some("xx".into()),
            SystemTime::now(),
        ));
        assert!(
            slot.get().is_none(),
            "got = some, want = none for another language"
        );
        let old = SystemTime::now() - FRESH - Duration::from_secs(1);
        slot.set(Vocabulary::new(&action(), language::current(), old));
        assert!(
            slot.get().is_some() && !slot.fresh(),
            "got = fresh, want = kept but stale"
        );
    }
}

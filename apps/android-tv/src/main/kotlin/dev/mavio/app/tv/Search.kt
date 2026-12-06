package dev.mavio.app.tv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.mavio.core.AppModel
import dev.mavio.core.Card
import dev.mavio.core.CardKind
import dev.mavio.core.CreditEntry
import dev.mavio.core.CreditJob
import dev.mavio.core.FoundPerson
import dev.mavio.core.RowContent
import dev.mavio.core.SearchResults
import dev.mavio.design.MavioRadius
import dev.mavio.design.MavioSpacing
import dev.mavio.ui.CardShape
import dev.mavio.ui.Caret
import dev.mavio.ui.Focusable
import dev.mavio.ui.LocalDiscover
import dev.mavio.ui.LocalTheme
import dev.mavio.ui.MavioIcon
import dev.mavio.ui.R
import dev.mavio.ui.StatusView
import dev.mavio.ui.TvScrolling
import dev.mavio.ui.TvTextInput
import dev.mavio.ui.discoverLanguage
import dev.mavio.ui.discovered
import dev.mavio.ui.focused
import dev.mavio.ui.rowTitle
import dev.mavio.ui.selectable
import dev.mavio.ui.shakes
import dev.mavio.ui.text
import dev.mavio.ui.theme
import dev.mavio.ui.titleKey
import dev.mavio.ui.tmdbId
import kotlinx.coroutines.delay
import mavio.acquisition.v1.Discover.DiscoveredTitle
import mavio.acquisition.v1.Discover.SearchTitlesResponse
import mavio.acquisition.v1.searchTitlesRequest

/** The keys of Search's keyboard, in six columns. */
private val KEYS = "abcdefghijklmnopqrstuvwxyz1234567890".toList()

/** The key in the middle of the letters, where focus enters the keyboard first. */
private const val MIDDLE_KEY = 'o'

/**
 * Search on a television (docs/tv.md §6.4), without the navigation bar:
 * on the left the query, a text field the system's input method types
 * into once OK is pressed on it, then space, delete and clear, and a
 * keyboard of letters and digits, where focus starts on its middle key;
 * on the right Home's rows while the query is empty, and each server's
 * results in rows by kind as it is typed, after a pause, never while the
 * input method composes. Back from the results moves focus to the
 * keyboard, and from the keyboard leaves the page, keeping the query.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SearchPage(model: AppModel, page: Page.Search) {
    // The field, which the input method and the keyboard type into, and the
    // page's text, which the assistant may set, follow each other.
    val field = remember { TextFieldState(page.text) }
    var composing by remember { mutableStateOf(false) }
    LaunchedEffect(field) {
        snapshotFlow { field.text.toString() to (field.composition != null) }.collect { (text, marked) ->
            composing = marked
            page.text = text
        }
    }
    LaunchedEffect(page.text) {
        if (field.text.toString() != page.text) field.setTextAndPlaceCursorAtEnd(page.text)
    }
    // The search runs after a pause in typing, on committed text only.
    LaunchedEffect(page.text, composing) {
        if (composing) return@LaunchedEffect
        val query = page.text.trim()
        if (query == page.query) return@LaunchedEffect
        delay(300)
        page.query = query
    }
    // Searched again, keeping the results shown, once the servers' data
    // changes, as choosing where adult content appears does.
    val revisions by model.revisions.collectAsStateWithLifecycle()
    LaunchedEffect(page.query, revisions) {
        val query = page.query
        val held = page.results?.first == query
        if (query.isEmpty() || (held && page.revisions == revisions)) return@LaunchedEffect
        if (!held) page.results = null
        val searched = query to runCatching { model.client.search(query) }
        page.revisions = revisions
        page.results = searched
    }
    // A new query's results show from their start, its rows from theirs.
    LaunchedEffect(page.query) {
        if (page.query == page.scrolled) return@LaunchedEffect
        page.scrolled = page.query
        page.found.scrollToItem(0)
        page.foundRows.reset()
    }
    val middle = remember { FocusRequester() }
    val keyboard = remember { FocusRequester() }
    val results = remember { FocusRequester() }
    LaunchedEffect(Unit) { page.focus.restore(middle) }
    var inResults by remember { mutableStateOf(false) }
    // The keyboard's element that had focus last, for back from the results to return to.
    var typed by remember { mutableStateOf<String?>(null) }
    val key = { name: String -> Modifier.focusKey(page.focus, name).onFocusChanged { if (it.isFocused) typed = name } }
    BackHandler(inResults) {
        val target = typed?.let { page.focus.of(it) } ?: middle
        runCatching { target.requestFocus() }
    }
    // The input method's Search moves focus to the first row of its results, once they show.
    var jump by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(jump, page.results) {
        val query = jump ?: return@LaunchedEffect
        val found = page.results?.takeIf { it.first == query } ?: return@LaunchedEffect
        if (found.second.getOrNull().orEmpty().any { it.cards.isNotEmpty() || it.people.isNotEmpty() }) {
            for (attempt in 1..10) {
                withFrameNanos {}
                if (runCatching { results.requestFocus(FocusDirection.Enter) }.getOrDefault(false)) break
            }
        }
        jump = null
    }
    val type = { c: String -> field.setTextAndPlaceCursorAtEnd(field.text.toString() + c) }
    val erase = { field.setTextAndPlaceCursorAtEnd(field.text.toString().dropLast(1)) }
    val density = LocalDensity.current
    val scrolling = remember(density) { with(density) { TvScrolling(200.dp.toPx(), 120.dp.toPx()) } }
    Row(Modifier.fillMaxSize().padding(start = theme.layout.margin), horizontalArrangement = Arrangement.spacedBy(theme.layout.gutter)) {
        // Focus entering the keyboard from the results returns to where it
        // was, or the first time to its middle key.
        Column(
            Modifier
                .width(480.dp)
                .padding(top = MavioSpacing.s48)
                .focusRequester(keyboard)
                .focusRestorer(middle)
                .focusGroup(),
            verticalArrangement = Arrangement.spacedBy(MavioSpacing.s16),
        ) {
            Query(field, key("query")) {
                val text = field.text.toString()
                page.text = text
                page.query = text.trim()
                if (page.query.isNotEmpty()) jump = page.query
            }
            Row(horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s8)) {
                val wide = Modifier.weight(1f).height(56.dp)
                SearchKey(stringResource(R.string.search_space), wide.then(key("space"))) { type(" ") }
                SearchKey(stringResource(R.string.search_backspace), wide.then(key("erase")), erase)
                SearchKey(stringResource(R.string.search_clear), wide.then(key("clear"))) { field.clearText() }
            }
            KEYS.chunked(6).forEach { line ->
                Row(horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s8)) {
                    line.forEach { c ->
                        val square = Modifier.weight(1f).aspectRatio(1f)
                        SearchKey(
                            c.uppercase(),
                            (if (c == MIDDLE_KEY) square.focusRequester(middle) else square).then(key("key/$c")),
                        ) { type(c.toString()) }
                    }
                }
            }
        }
        // Its rows keep only a little room for a focused card to grow.
        val narrow = theme.copy(layout = theme.layout.copy(margin = 24.dp))
        CompositionLocalProvider(LocalTheme provides narrow, LocalBringIntoViewSpec provides scrolling) {
            Box(
                Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .onFocusChanged { inResults = it.hasFocus }
                    .focusRequester(results)
                    .focusGroup(),
            ) {
                if (page.query.isEmpty()) Suggestions(model, page) else Results(model, page)
            }
        }
    }
}

/**
 * The query, a text field with the search icon: the input method opens on
 * OK, its action Search running [onSearch]. Without focus it shows a
 * blinking accent caret, with focus a white frame and its own caret.
 */
@Composable
private fun Query(state: TextFieldState, modifier: Modifier, onSearch: () -> Unit) {
    val interactions = remember { MutableInteractionSource() }
    val focused by interactions.collectIsFocusedAsState()
    val shape = RoundedCornerShape(MavioRadius.lg)
    val style = theme.type.title3.text
    TvTextInput(
        state,
        style.copy(color = theme.colors.textPrimary),
        modifier.shakes(),
        imeAction = ImeAction.Search,
        interactionSource = interactions,
        onAction = onSearch,
        decorator = { inner ->
            Row(
                Modifier
                    .fillMaxWidth()
                    .heightIn(min = 64.dp)
                    .background(theme.colors.surfaceRaised, shape)
                    .border(if (focused) 3.dp else 0.dp, if (focused) Color.White else Color.Transparent, shape)
                    .padding(horizontal = 20.dp),
                horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                MavioIcon(R.drawable.ic_search, size = 28.dp, tint = theme.colors.textSecondary)
                Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f, fill = false)) { inner() }
                    if (!focused) Caret(Modifier)
                    if (state.text.isEmpty()) {
                        Text(stringResource(R.string.search_placeholder), style = style, color = theme.colors.textTertiary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        },
    )
}

/** A key of the keyboard: `color.fill`, white with black text with focus. */
@Composable
private fun RowScope.SearchKey(label: String, modifier: Modifier, onClick: () -> Unit) {
    val state = remember { Focusable() }
    val focused = state.focused()
    Box(
        modifier
            .shakes()
            .clip(RoundedCornerShape(MavioRadius.lg))
            .background(if (focused) Color.White else theme.colors.fill)
            .selectable(state, onClick),
        Alignment.Center,
    ) {
        Text(label, style = theme.type.headline.text, color = if (focused) Color.Black else theme.colors.textPrimary, maxLines = 1)
    }
}

/** Home's rows, while nothing is searched. */
@Composable
private fun Suggestions(model: AppModel, page: Page.Search) {
    val home by model.home.collectAsStateWithLifecycle()
    val signedIn by model.signedIn.collectAsStateWithLifecycle()
    val pages = LocalPages.current
    val actions = remember(pages) { HomeActions(open = pages::open, play = { pages.play(it.serverId, it.itemId, it.title) }) }
    if (home.isEmpty() || home.all { it.content == RowContent.Loading }) {
        StatusView(stringResource(R.string.state_loading))
        return
    }
    LazyColumn(
        Modifier.fillMaxSize(),
        state = page.list,
        contentPadding = PaddingValues(top = MavioSpacing.s32, bottom = MavioSpacing.s48),
    ) {
        itemsIndexed(home, key = { _, row -> row.id }) { _, row ->
            HomeShelf(row, rowTitle(row), signedIn.size > 1, page.rows.of(row.id), entry = null, page.focus, actions)
        }
    }
}

/** The rows of a server's results by the kind of their cards, in this order, each with one shape of card. */
private enum class ResultRow(val title: Int, val shape: CardShape) {
    Movies(R.string.search_movies, CardShape.Poster),
    Series(R.string.search_series, CardShape.Poster),
    Episodes(R.string.search_episodes, CardShape.Thumb),
    More(R.string.search_more, CardShape.Poster),
}

/** The row of the results a card of [kind] shows in. */
private fun rowOf(kind: CardKind): ResultRow = when (kind) {
    CardKind.MOVIE, CardKind.JAV -> ResultRow.Movies
    CardKind.SERIES -> ResultRow.Series
    CardKind.EPISODE -> ResultRow.Episodes
    else -> ResultRow.More
}

/** Whether a title Discover finds shows among the results: one with a poster that enough people voted on or look at. */
private fun DiscoveredTitle.worthShowing(): Boolean = posterUrl.isNotEmpty() && (voteCount >= 5 || popularity >= 3)

/**
 * Each server's results in rows by kind, then the people credited, or that
 * it can't be reached; then the titles Discover finds.
 */
@Composable
private fun Results(model: AppModel, page: Page.Search) {
    val signedIn by model.signedIn.collectAsStateWithLifecycle()
    val several = signedIn.size > 1
    val pages = LocalPages.current
    val result = page.results?.takeIf { it.first == page.query }?.second
    val list = result?.getOrNull()
    // The titles the server that discovers finds, from Discover.
    val discovery = LocalDiscover.current.discovery
    val found = if (discovery == null) null else {
        discovered(
            discovery.serverId,
            "SearchTitles",
            remember(page.query) {
                searchTitlesRequest {
                    query = page.query
                    language = discoverLanguage
                    this.page = 1
                }
            },
            SearchTitlesResponse::parseFrom,
        ).value
    }
    val titles = found?.getOrNull()?.titlesList.orEmpty().filter { it.worthShowing() }.distinctBy(::titleKey)
    LazyColumn(
        Modifier.fillMaxSize(),
        state = page.found,
        contentPadding = PaddingValues(top = MavioSpacing.s32, bottom = MavioSpacing.s48),
    ) {
        val searching = result == null || (discovery != null && found == null)
        val shown = list.orEmpty().any { it.cards.isNotEmpty() || it.people.isNotEmpty() || it.error != null } || titles.isNotEmpty()
        when {
            result?.isFailure == true && titles.isEmpty() -> item("error") {
                StatusView(stringResource(R.string.state_error), Modifier.padding(top = MavioSpacing.s48), icon = R.drawable.ic_error)
            }
            // One spinner while nothing is drawn yet, and No Results once all answered with nothing.
            !shown && searching -> item("searching") {
                Box(Modifier.fillMaxWidth().padding(top = MavioSpacing.s80), Alignment.Center) { CircularProgressIndicator() }
            }
            !shown -> item("none") {
                StatusView(stringResource(R.string.search_no_results), Modifier.padding(top = MavioSpacing.s48), icon = R.drawable.ic_search)
            }
            // A server's results show once it answers with some, never while it searches.
            else -> list.orEmpty().forEach { found -> serverResults(found, several, page) { pages.open(it) } }
        }
        // From Discover after every server's rows.
        if (discovery != null && titles.isNotEmpty()) {
            item("discover") {
                TvShelf(stringResource(R.string.search_discover), page.foundRows.of("discover")) {
                    items(titles, key = { "discover/${titleKey(it)}" }) { t ->
                        TvTitleCard(t, Modifier.focusKey(page.focus, "discover/${titleKey(t)}")) {
                            pages.openTitle(discovery.serverId, t.mediaKindValue, t.tmdbId)
                        }
                    }
                }
            }
        }
    }
}

/**
 * A server's results: its cards in a row for each kind, titled by the
 * kind, or the kind on the server when there are several, then the people
 * credited on them whose names match under People, or People on the
 * server; or that it can't be reached.
 */
private fun LazyListScope.serverResults(
    found: SearchResults,
    several: Boolean,
    page: Page.Search,
    open: (Card) -> Unit,
) {
    if (found.error != null) {
        item("error/${found.serverId}") {
            Row(
                Modifier.padding(horizontal = theme.layout.margin, vertical = MavioSpacing.s12),
                horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s8),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                MavioIcon(R.drawable.ic_offline, size = 24.dp, tint = theme.colors.textTertiary)
                Text(
                    stringResource(R.string.home_server_unreachable, found.serverName),
                    style = theme.type.callout.text,
                    color = theme.colors.textTertiary,
                )
            }
        }
        return
    }
    val rows = found.cards.groupBy { rowOf(it.kind) }
    ResultRow.entries.forEach { row ->
        val cards = rows[row].orEmpty()
        if (cards.isEmpty()) return@forEach
        val id = "${row.name}/${found.serverId}"
        item(id) {
            val kind = stringResource(row.title)
            TvShelf(if (several) stringResource(R.string.search_kind_on, kind, found.serverName) else kind, page.foundRows.of(id)) {
                items(cards, key = { "${it.serverId}/${it.itemId}" }) { card ->
                    TvItemCard(card, Modifier.focusKey(page.focus, "${card.serverId}/${card.itemId}"), shape = row.shape) { open(card) }
                }
            }
        }
    }
    if (found.people.isNotEmpty()) {
        val id = "people/${found.serverId}"
        item(id) {
            val title = if (several) stringResource(R.string.search_people_on, found.serverName) else stringResource(R.string.search_people)
            TvShelf(title, page.foundRows.of(id)) {
                items(found.people, key = { "person/${found.serverId}/${it.personId}" }) { person ->
                    SearchPerson(found.serverId, person, Modifier.focusKey(page.focus, "person/${found.serverId}/${person.personId}"))
                }
            }
        }
    }
}

/** A person a search finds by name, as the cast's, with the number of the server's items they are credited on. */
@Composable
private fun SearchPerson(serverId: String, found: FoundPerson, modifier: Modifier) {
    val count = found.itemCount.toInt()
    val label = pluralStringResource(R.plurals.library_item_count, count, count)
    PersonLink(serverId, CreditEntry(found.personId, found.name, label, cast = false, job = CreditJob.OTHER, photo = found.photo), modifier)
}

package dev.mavio.app.tv

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.mavio.core.AppModel
import dev.mavio.core.Card
import dev.mavio.core.CardKind
import dev.mavio.core.CreditEntry
import dev.mavio.core.CreditJob
import dev.mavio.core.Details
import dev.mavio.core.PersonDetails
import dev.mavio.design.MavioRadius
import dev.mavio.design.MavioSpacing
import dev.mavio.ui.Artwork
import dev.mavio.ui.CardShape
import dev.mavio.ui.R
import dev.mavio.ui.StatusView
import dev.mavio.ui.TvScrolling
import dev.mavio.ui.crewOrder
import dev.mavio.ui.isCast
import dev.mavio.ui.jobName
import dev.mavio.ui.label
import dev.mavio.ui.personFacts
import dev.mavio.ui.text
import dev.mavio.ui.theme
import kotlinx.coroutines.CancellationException

/**
 * An item's whole cast and crew (docs/tv.md §6.2), as a catalog of
 * Discover: under its name the cast in billing order, the guest stars,
 * then the crew by job, each in a grid; or the crew alone, which View Full
 * Crew opens. Focus starts on the first person.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun CreditsPage(model: AppModel, page: Page.Credits) {
    var details by remember(page) { mutableStateOf<Details?>(null) }
    var failure by remember(page) { mutableStateOf<String?>(null) }
    var attempt by remember { mutableIntStateOf(0) }
    LaunchedEffect(page, attempt) {
        try {
            details = model.client.details(page.serverId, page.itemId)
            failure = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failure = e.message ?: e.toString()
        }
    }
    val shown = details
    Box(Modifier.fillMaxSize().background(theme.colors.tvBackground)) {
        when {
            shown != null -> {
                val credits = if (page.crew) shown.credits.filter { !it.job.isCast } else shown.credits
                val groups = (listOf(CreditJob.ACTOR, CreditJob.GUEST_STAR) + crewOrder)
                    .map { job -> job to credits.filter { it.job == job } }
                    .filter { it.second.isNotEmpty() }
                val focus = page.focus
                val first = focus.of("first")
                LaunchedEffect(Unit) { focus.restore(first) }
                val density = LocalDensity.current
                val scrolling = remember(density) { with(density) { TvScrolling(200.dp.toPx(), 120.dp.toPx()) } }
                CompositionLocalProvider(LocalBringIntoViewSpec provides scrolling) {
                    LazyVerticalGrid(
                        GridCells.Adaptive(180.dp),
                        Modifier.fillMaxSize(),
                        state = page.grid,
                        contentPadding = PaddingValues(start = theme.layout.margin, end = theme.layout.margin, bottom = MavioSpacing.s48),
                        horizontalArrangement = Arrangement.spacedBy(theme.layout.gutter),
                        verticalArrangement = Arrangement.spacedBy(MavioSpacing.s24),
                    ) {
                        gridLine("header") {
                            Text(
                                stringResource(if (page.crew) R.string.credits_full_crew else R.string.item_cast),
                                Modifier.padding(top = MavioSpacing.s48),
                                style = theme.type.title1.text,
                                fontWeight = FontWeight.Bold,
                                maxLines = 1,
                            )
                        }
                        if (credits.isEmpty()) {
                            gridLine("none") {
                                Text(stringResource(R.string.credits_none), style = theme.type.body.text, color = theme.colors.textSecondary)
                            }
                        }
                        groups.forEachIndexed { g, (job, people) ->
                            gridLine("group/$job") {
                                Text(stringResource(job.label), Modifier.padding(top = MavioSpacing.s16), style = theme.type.title3.text)
                            }
                            items(people.size, key = { "$job/$it" }) { i ->
                                val credit = people[i]
                                val key = if (g == 0 && i == 0) "first" else "$job/$i"
                                // The cast's characters, and what the crew's Other did.
                                val role = if (job.isCast) credit.role else if (job == CreditJob.OTHER) credit.role?.let { jobName(it) } else null
                                Box(Modifier.fillMaxWidth(), Alignment.TopCenter) {
                                    PersonLink(page.serverId, credit.copy(role = role), Modifier.focusKey(focus, key))
                                }
                            }
                        }
                    }
                }
            }
            failure != null -> StatusView(
                stringResource(R.string.state_error),
                icon = R.drawable.ic_error,
                message = failure,
                action = stringResource(R.string.action_retry) to { attempt++ },
            )
            else -> CircularProgressIndicator(Modifier.align(Alignment.Center), color = Color.White)
        }
    }
}

/** A credited person's card, opening their page when the server names them. */
@Composable
internal fun PersonLink(serverId: String, credit: CreditEntry, modifier: Modifier) {
    val pages = LocalPages.current
    PersonCard(credit, modifier) { if (credit.personId.isNotEmpty()) pages.openPerson(serverId, credit.personId) }
}

/**
 * A person of a server on a television (docs/clients.md §6.3.19), as
 * tvOS's: their photo beside their name, dates, birthplace and biography,
 * which More shows whole, then the movies, series and episodes of the
 * server crediting them, each a row, opening their details. Focus starts
 * on More, or on the first card without a biography. Their links to the
 * web are left out, as nothing opens a web page on a television.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun PersonPage(model: AppModel, page: Page.Person) {
    val revisions by model.revisions.collectAsStateWithLifecycle()
    var person by remember(page) { mutableStateOf<PersonDetails?>(null) }
    var failure by remember(page) { mutableStateOf<String?>(null) }
    var attempt by remember { mutableIntStateOf(0) }
    LaunchedEffect(page, revisions[page.serverId], attempt) {
        try {
            person = model.client.person(page.serverId, page.personId)
            failure = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (person == null) failure = e.message ?: e.toString()
        }
    }
    val shown = person
    Box(Modifier.fillMaxSize().background(theme.colors.tvBackground)) {
        when {
            shown != null -> PersonContent(shown, page)
            failure != null -> StatusView(
                stringResource(R.string.state_error),
                icon = R.drawable.ic_error,
                message = failure,
                action = stringResource(R.string.action_retry) to { attempt++ },
            )
            else -> CircularProgressIndicator(Modifier.align(Alignment.Center), color = Color.White)
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PersonContent(person: PersonDetails, page: Page.Person) {
    val pages = LocalPages.current
    val focus = page.focus
    val rows = listOf(
        Triple("movies", R.string.person_movies, person.items.filter { it.kind == CardKind.MOVIE }),
        Triple("series", R.string.person_series, person.items.filter { it.kind == CardKind.SERIES }),
        Triple("episodes", R.string.person_episodes, person.items.filter { it.kind == CardKind.EPISODE }),
    ).filter { it.third.isNotEmpty() }
    val start = if (person.overview != null) "more" else rows.firstOrNull()?.let { (id, _, cards) -> "$id/${cards.first().itemId}" }
    LaunchedEffect(Unit) { focus.restore(start?.let { focus.of(it) }) }
    val density = LocalDensity.current
    val scrolling = remember(density) { with(density) { TvScrolling(200.dp.toPx(), 120.dp.toPx()) } }
    CompositionLocalProvider(LocalBringIntoViewSpec provides scrolling) {
        LazyColumn(Modifier.fillMaxSize(), state = page.list, contentPadding = PaddingValues(top = MavioSpacing.s48, bottom = MavioSpacing.s48)) {
            item(key = "header") { PersonHeader(person, page) }
            rows.forEach { (id, title, cards) ->
                item(key = id) {
                    TvShelf(stringResource(title), page.rows.of(id), badge = {
                        Text(cards.size.toString(), style = theme.type.callout.text, color = theme.colors.textSecondary)
                    }) {
                        items(cards, key = { it.itemId }) { c: Card ->
                            TvItemCard(c, Modifier.focusKey(focus, "$id/${c.itemId}"), shape = if (id == "episodes") CardShape.Thumb else CardShape.Poster) {
                                pages.open(c)
                            }
                        }
                    }
                }
            }
            if (person.items.isEmpty()) item(key = "none") {
                Text(
                    stringResource(R.string.person_none),
                    Modifier.padding(start = theme.layout.margin, end = theme.layout.margin, top = MavioSpacing.s32),
                    style = theme.type.body.text,
                    color = theme.colors.textSecondary,
                )
            }
        }
    }
}

/** A person's photo, a poster wide, beside their name, facts and biography, at most 960 points wide. */
@Composable
private fun PersonHeader(person: PersonDetails, page: Page.Person) {
    val facts = personFacts(person)
    Row(
        Modifier.fillMaxWidth().padding(horizontal = theme.layout.margin).padding(bottom = MavioSpacing.s16),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s48),
    ) {
        Artwork(
            person.photo?.url,
            Modifier
                .width(theme.layout.poster)
                .aspectRatio(2f / 3f)
                .clip(RoundedCornerShape(MavioRadius.lg)),
            icon = R.drawable.ic_profile,
            contentDescription = person.name,
        )
        Column(Modifier.widthIn(max = 960.dp), verticalArrangement = Arrangement.spacedBy(MavioSpacing.s12)) {
            Text(person.name, style = theme.type.title1.text, fontWeight = FontWeight.Bold)
            facts.forEach { Text(it, style = theme.type.callout.text, color = theme.colors.textSecondary) }
            person.overview?.let { overview ->
                Text(overview, style = theme.type.body.text, maxLines = if (page.more) Int.MAX_VALUE else 6, overflow = TextOverflow.Ellipsis)
                TvLink(
                    stringResource(if (page.more) R.string.person_less else R.string.person_more),
                    Modifier.focusKey(page.focus, "more"),
                    theme.colors.accentText,
                ) { page.more = !page.more }
            }
        }
    }
}

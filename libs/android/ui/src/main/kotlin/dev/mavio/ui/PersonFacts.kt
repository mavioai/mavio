package dev.mavio.ui

import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import dev.mavio.core.PersonDetails
import java.time.Instant
import java.time.Period
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/**
 * A person's facts under their name on their page (docs/clients.md
 * §6.3.19), each a line: their birth date and age, or age at death, their
 * birthplace and their death date.
 */
@Composable
fun personFacts(person: PersonDetails): List<String> {
    val format = DateTimeFormatter.ofLocalizedDate(FormatStyle.LONG)
    val day = { i: Instant -> i.atZone(ZoneId.systemDefault()).toLocalDate() }
    return listOfNotNull(
        person.born?.let {
            val age = Period.between(day(it), day(person.died ?: Instant.now())).years
            stringResource(R.string.person_born, day(it).format(format), age.toString())
        },
        person.birthPlace,
        person.died?.let { stringResource(R.string.person_died, day(it).format(format)) },
    )
}

package dev.mavio.admin

import org.junit.Assert.assertEquals
import org.junit.Test

class KeyedTest {
    // A few strings named by key, as the design system's, with {name} arguments.
    private val strings = mapOf(
        "activityTitle.user.created" to "{user} created {target}",
        "activityTitle.library.scanned" to "Scanned {library}",
        "taskName.library.scanFolder" to "Scan {folder}",
        "taskDescription.library.scanFolder" to "Scans {folder} for changes",
        "jobKind.library.scanFolder" to "Folder scan",
        "jobKind.library" to "Library",
    )
    private val keyed: KeyedLookup = lookup@{ key, args ->
        var s = strings[key] ?: return@lookup null
        for (name in Regex("\\{(\\w+)\\}").findAll(s).map { it.groupValues[1] }.toList()) {
            s = s.replace("{$name}", args[name] ?: return@lookup null)
        }
        s
    }

    @Test
    fun kindKey() {
        val cases = listOf(
            "library.scan_folder" to "library.scanFolder",
            "metadata.refresh_all_items" to "metadata.refreshAllItems",
            "backup" to "backup",
            "a_B" to "a_B",
        )
        for ((kind, want) in cases) assertEquals("kindKey($kind)", want, kindKey(kind))
    }

    @Test
    fun activityTitle() {
        data class Case(val name: String, val title: String, val attributes: Map<String, String>, val want: String)
        val cases = listOf(
            Case("no key", "Server title", mapOf("titleArg.user" to "ann"), "Server title"),
            Case("keyed", "x", mapOf("titleKey" to "activityTitle.user.created", "titleArg.user" to "ann", "titleArg.target" to "bob"), "ann created bob"),
            Case("missing argument", "Server title", mapOf("titleKey" to "activityTitle.user.created", "titleArg.user" to "ann"), "Server title"),
            Case("unknown key", "Server title", mapOf("titleKey" to "activityTitle.nope"), "Server title"),
            Case(
                "argument by key",
                "x",
                mapOf("titleKey" to "activityTitle.library.scanned", "titleArg.library" to "library", "titleArgKey.library" to "jobKind.library"),
                "Scanned Library",
            ),
            Case(
                "argument by unknown key",
                "x",
                mapOf("titleKey" to "activityTitle.library.scanned", "titleArg.library" to "Movies", "titleArgKey.library" to "jobKind.nope"),
                "Scanned Movies",
            ),
        )
        for (c in cases) assertEquals(c.name, c.want, activityTitle(c.title, c.attributes, keyed))
    }

    @Test
    fun tasks() {
        val args = mapOf("folder" to "/media")
        assertEquals("Scan /media", taskName("Scan folder", "library.scan_folder", "", args, keyed))
        assertEquals("Scans /media for changes", taskDescription("Scans", "library.scan_folder", "", args, keyed))
        assertEquals("Plugin task", taskName("Plugin task", "library.scan_folder", "plugin", args, keyed))
        assertEquals("Plugin desc", taskDescription("Plugin desc", "library.scan_folder", "plugin", args, keyed))
        assertEquals("Scan folder", taskName("Scan folder", "library.scan_folder", "", emptyMap(), keyed))
        assertEquals("Other", taskName("Other", "other.kind", "", args, keyed))
    }

    @Test
    fun jobKind() {
        assertEquals("Folder scan", jobKind("library.scan_folder", keyed))
        assertEquals("other.kind", jobKind("other.kind", keyed))
    }
}

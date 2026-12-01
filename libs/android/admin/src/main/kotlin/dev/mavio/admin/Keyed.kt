package dev.mavio.admin

import android.content.Context
import dev.mavio.design.MavioStrings
import mavio.system.v1.ActivityOuterClass.Activity
import mavio.system.v1.TaskOuterClass.Task

// What the server names by key (docs/clients.md §6.6): an activity's title,
// a server task's name and description and a job's kind, in the user's
// language, falling back to the server's English.

/** Looks up a string the server names by key with its arguments; null when there is none. */
internal typealias KeyedLookup = (key: String, args: Map<String, String>) -> String?

private fun Context.lookup(): KeyedLookup = { key, args -> MavioStrings.keyed(this, key, args) }

/** A kind's part of a key: an underscore and a lowercase letter become the letter uppercased ("library.scan_folder" → "library.scanFolder"). */
internal fun kindKey(kind: String): String = Regex("_([a-z])").replace(kind) { it.groupValues[1].uppercase() }

/**
 * An activity's title from its titleKey attribute, with the titleArg.<name>
 * attributes as arguments, a titleArgKey.<name> naming an argument's own
 * string; else the server's title.
 */
internal fun activityTitle(title: String, attributes: Map<String, String>, keyed: KeyedLookup): String {
    val key = attributes["titleKey"] ?: return title
    val args = attributes.filterKeys { it.startsWith("titleArg.") }.mapKeys { it.key.removePrefix("titleArg.") }.toMutableMap()
    attributes.forEach { (k, v) ->
        if (k.startsWith("titleArgKey.")) keyed(v, args)?.let { args[k.removePrefix("titleArgKey.")] = it }
    }
    return keyed(key, args) ?: title
}

/** A task's name by its kind and arguments when it is the server's own, else as the server names it. */
internal fun taskName(name: String, kind: String, pluginId: String, args: Map<String, String>, keyed: KeyedLookup): String =
    (if (pluginId.isEmpty()) keyed("taskName.${kindKey(kind)}", args) else null) ?: name

/** A task's description, as [taskName]. */
internal fun taskDescription(description: String, kind: String, pluginId: String, args: Map<String, String>, keyed: KeyedLookup): String =
    (if (pluginId.isEmpty()) keyed("taskDescription.${kindKey(kind)}", args) else null) ?: description

/** A job's kind as the user reads it, else the kind itself. */
internal fun jobKind(kind: String, keyed: KeyedLookup): String = keyed("jobKind.${kindKey(kind)}", emptyMap()) ?: kind

/** The activity's title in the user's language. */
fun Activity.localTitle(context: Context): String = activityTitle(title, attributesMap, context.lookup())

/** The task's name in the user's language. */
fun Task.localName(context: Context): String = taskName(name, kind, pluginId, argsMap, context.lookup())

/** The task's description in the user's language. */
fun Task.localDescription(context: Context): String = taskDescription(description, kind, pluginId, argsMap, context.lookup())

/** A job's kind in the user's language. */
fun jobKindLabel(context: Context, kind: String): String = jobKind(kind, context.lookup())

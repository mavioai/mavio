// The menus of a server's settings: a second level holding the sections of
// one concern, apart from the settings themselves, which load as they are
// first opened, for the television's Back to find a section's menu; the
// pages of sections the address names; and the advanced tools, which the
// app's sidebar lists once pinned.
import { t } from "../i18n.ts";
import type { IconName } from "../icon.tsx";

/** A menu of the server's settings. */
export type MenuId = "media" | "acquiring" | "maintenance";

/** The sections of each menu, in their order. */
export const menuSections: Record<MenuId, readonly string[]> = {
  media: ["libraries", "storage", "transcoding"],
  acquiring: ["acquisition", "wanted", "downloads", "subtitles"],
  maintenance: ["activity", "issues", "tasks", "logs", "backups", "api-keys"],
};

export function isMenu(s: string | undefined): s is MenuId {
  return s !== undefined && Object.hasOwn(menuSections, s);
}

/** The menu holding a section, if any. */
export function menuOf(section: string): MenuId | undefined {
  return (Object.keys(menuSections) as MenuId[]).find((m) => menuSections[m].includes(section));
}

/**
 * The pages of the sections kept in the address under the section's own
 * key, as ?acquisition=qualities: those of Acquisition and of Subtitles.
 */
export const sectionPages: Readonly<Record<"acquisition" | "subtitles" | "music", readonly string[]>> = {
  acquisition: ["profile", "qualities", "formats", "format", "delays", "releases", "client", "options", "requests", "blocklist", "lists", "titleRules", "libraryRules"],
  subtitles: ["profile", "settings", "sync", "translation", "transcriptions", "transcription"],
  music: ["accounts", "audio", "lyrics", "taste", "history", "plugins", "manage"],
};

/**
 * Whether the address names a page of a section that does not exist, as
 * ?acquisition=nothing: the address names only pages that do.
 */
export function namesNoPage(section: string, search: { acquisition?: string; subtitles?: string; music?: string }): boolean {
  if (section !== "acquisition" && section !== "subtitles" && section !== "music") return false;
  const page = search[section];
  return page !== undefined && !sectionPages[section].includes(page);
}

/**
 * An advanced tool: a section of the settings' Advanced group, which can be
 * pinned to the sidebar's Features group to open in the app's own layout.
 */
export type ToolId = "indexer-search";

/** The advanced tools, in their order. */
export const tools: readonly ToolId[] = ["indexer-search"];

/** How each tool shows, in the settings and in the sidebar. */
export const toolLooks: Record<ToolId, { icon: IconName; color: string; title: () => string }> = {
  "indexer-search": { icon: "indexers", color: "#0A84FF", title: () => t("indexers.title") },
};

export function isTool(s: string): s is ToolId {
  return (tools as readonly string[]).includes(s);
}

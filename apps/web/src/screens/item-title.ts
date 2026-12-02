// An item's title as the screens show it.
import { type Item, ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";

/** An item's title: a JAV work's led by its code, as "SSIS-001 Title". */
export function headerTitle(item: Pick<Item, "kind" | "code" | "name">): string {
  if (item.kind !== ItemKind.JAV || !item.code || item.name.startsWith(item.code)) return item.name;
  return item.name ? `${item.code} ${item.name}` : item.code;
}

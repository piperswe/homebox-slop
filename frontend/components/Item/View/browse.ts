import type { EntitySummary } from "~/lib/api/types/data-contracts";

/** Presentation for a read-only list whose caller owns paging and navigation. */
export interface ItemBrowseView {
  href: (item: EntitySummary) => string;
  /** Short facts, shown with a “·” between them. */
  details: (item: EntitySummary) => string[] | undefined;
  photoUrl?: (attachmentURL: string) => string;
}

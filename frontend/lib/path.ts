/** Stands between a place or tag and the one inside it, in lists, breadcrumbs, labels and the cable search. */
export const PATH_SEPARATOR = ">";

const JOIN = ` ${PATH_SEPARATOR} `;

/** Writes a path, outermost first: "House > Garage > Shelf". */
export const joinPath = (names: string[]) => names.join(JOIN);

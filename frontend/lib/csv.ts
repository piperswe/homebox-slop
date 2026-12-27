// Keep this rule in sync with backend reporting/csv_formula.go. Extra
// apostrophes preserve literal quote-prefixed formulas through a round trip.
export function neutralizeCsvCell(text: string): string {
  const unquoted = text.replace(/^'+/, "");
  return /^[ \t\r\n]*[=+\-@]|^[\t\r]/.test(unquoted) ? `'${text}` : text;
}

/** The count a "visitors in the range" figure states: the range's total,
 * never less than the rows held (a missing or smaller total counts the rows). */
export function visitorCount(rows: number, total?: number): number {
  return Math.max(total ?? rows, rows)
}

/** A count with a comma between thousands (1,500), the same in every
 * browser language: no Intl, no toLocaleString (#49). */
export function groupThousands(n: number): string {
  return String(Math.trunc(n)).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
}

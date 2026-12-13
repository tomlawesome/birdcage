/** A count with a comma between thousands (1,500), the same in every
 * browser language: no Intl, no toLocaleString (#49). */
export function groupThousands(n: number): string {
  return String(Math.trunc(n)).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
}

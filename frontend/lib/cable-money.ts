// The preview contains integral minor units. Place the decimal point without
// converting through a fractional JS number or rounding a second time.
export function formatCableAmount(amount: number, decimals: number) {
  const digits = Math.abs(amount)
    .toString()
    .padStart(decimals + 1, "0");
  const sign = amount < 0 ? "-" : "";
  return sign + (decimals ? digits.slice(0, -decimals) + "." + digits.slice(-decimals) : digits);
}

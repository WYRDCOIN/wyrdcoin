export const RAW_PER_WYR = 10n ** 30n;

const RAW_PATTERN = /^\d+$/;
const WYRD_PATTERN = /^(?:\d+)(?:\.\d*)?$/;

export function formatWyrd(raw) {
  if (typeof raw !== 'string' || !RAW_PATTERN.test(raw)) throw new TypeError('Invalid raw amount.');
  const value = BigInt(raw);
  const whole = value / RAW_PER_WYR;
  const fractional = (value % RAW_PER_WYR).toString().padStart(30, '0').replace(/0+$/, '');
  return fractional ? `${whole}.${fractional}` : whole.toString();
}

export function parseWyrd(value) {
  if (typeof value !== 'string') return null;
  const input = value.trim();
  if (!WYRD_PATTERN.test(input)) return null;
  const [whole, fractional = ''] = input.split('.');
  if (fractional.length > 30) return null;
  const raw = BigInt(whole) * RAW_PER_WYR + BigInt((fractional + '0'.repeat(30)).slice(0, 30));
  return raw > 0n ? raw.toString() : null;
}

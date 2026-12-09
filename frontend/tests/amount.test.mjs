import assert from 'node:assert/strict';
import test from 'node:test';
import {formatWyrd, parseWyrd, RAW_PER_WYR} from '../public/amount.mjs';

test('converts WYRD decimal values to exact raw strings', () => {
  assert.equal(parseWyrd('1'), RAW_PER_WYR.toString());
  assert.equal(parseWyrd('0.1'), '100000000000000000000000000000');
  assert.equal(parseWyrd('2.000000000000000000000000000001'), '2000000000000000000000000000001');
  assert.equal(parseWyrd('  12.50  '), '12500000000000000000000000000000');
  for (const value of ['', '0', '0.000', '-1', '+1', '1e3', '1 00', '1.0000000000000000000000000000001', '.5']) {
    assert.equal(parseWyrd(value), null, value);
  }
});

test('formats raw values to precise, trimmed WYRD decimals', () => {
  assert.equal(formatWyrd('0'), '0');
  assert.equal(formatWyrd(RAW_PER_WYR.toString()), '1');
  assert.equal(formatWyrd('100000000000000000000000000000'), '0.1');
  assert.equal(formatWyrd('2000000000000000000000000000001'), '2.000000000000000000000000000001');
  assert.throws(() => formatWyrd('1.2'), /Invalid raw amount/);
});

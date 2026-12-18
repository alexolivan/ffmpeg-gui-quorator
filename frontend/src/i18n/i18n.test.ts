import { describe, expect, it } from 'vitest';
import en from './en.json';
import es from './es.json';
import ca from './ca.json';

function flattenKeys(obj: Record<string, unknown>, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${key}` : key;
    if (value && typeof value === 'object' && !Array.isArray(value)) {
      Object.assign(out, flattenKeys(value as Record<string, unknown>, full));
    } else {
      out[full] = String(value ?? '');
    }
  }
  return out;
}

describe('i18n locale parity', () => {
  const base = flattenKeys(en);

  for (const [lang, locale] of Object.entries({ es, ca })) {
    it(`${lang}.json matches every key in en.json with non-empty values`, () => {
      const target = flattenKeys(locale);
      const missing = Object.keys(base).filter((k) => !(k in target));
      const extra = Object.keys(target).filter((k) => !(k in base));
      const empty = Object.entries(target)
        .filter(([, v]) => v.trim() === '')
        .map(([k]) => k);

      expect(missing).toEqual([]);
      expect(extra).toEqual([]);
      expect(empty).toEqual([]);
    });
  }
});

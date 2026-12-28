import { expect, test } from 'vitest'

// Every dropdown and date picker is Hoursettle's own, so none of them change
// from one browser to the next.
const sources = import.meta.glob<string>('./**/*.vue', { query: '?raw', import: 'default', eager: true })

test('no page uses a dropdown or picker from the browser', () => {
  expect(Object.keys(sources).length).toBeGreaterThan(50)
  const native = /<(select|datalist)[\s>]|type="(date|month|week|time|datetime-local|color)"/
  expect(Object.keys(sources).filter((file) => native.test(sources[file]!))).toEqual([])
})

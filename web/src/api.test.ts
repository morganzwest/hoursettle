import { beforeEach, expect, test } from 'vitest'
import { nextTick, ref } from 'vue'
import { ApiError, useChoice } from './api'

// Each request waits for the test to answer it.
let asked: { chosen: string; answer: (text: string) => void; fail: () => void }[] = []
beforeEach(() => {
  asked = []
})
const settled = () => new Promise((done) => setTimeout(done))

function open() {
  const month = ref('2026-01')
  const load = (chosen: string) =>
    new Promise<string>((answer, reject) => asked.push({ chosen, answer, fail: () => reject(new ApiError(0, 'No connection.')) }))
  const { data, shown, old, error } = useChoice(() => month.value, load)
  return { month, now: () => ({ data: data.value, shown: shown.value, old: old.value, error: error.value }) }
}

test('an answer is named by the choice it was for, and is old until the next one', async () => {
  const { month, now } = open()
  expect(now()).toEqual({ data: null, shown: undefined, old: false, error: '' })
  asked[0]!.answer('January')
  await settled()
  expect(now()).toEqual({ data: 'January', shown: '2026-01', old: false, error: '' })

  month.value = '2026-02'
  expect(now()).toEqual({ data: 'January', shown: '2026-01', old: true, error: '' })
  await nextTick()
  expect(asked.map((a) => a.chosen)).toEqual(['2026-01', '2026-02'])
  asked[1]!.answer('February')
  await settled()
  expect(now()).toEqual({ data: 'February', shown: '2026-02', old: false, error: '' })
})

test('after an error the last answer is still old, and another choice can be made', async () => {
  const { month, now } = open()
  asked[0]!.answer('January')
  await settled()
  month.value = '2026-02'
  await nextTick()
  asked[1]!.fail()
  await settled()
  expect(now()).toEqual({ data: 'January', shown: '2026-01', old: true, error: 'No connection.' })

  month.value = '2026-03'
  await nextTick()
  asked[2]!.answer('March')
  await settled()
  expect(now()).toEqual({ data: 'March', shown: '2026-03', old: false, error: '' })
})

test('a slow answer to an earlier choice is never used', async () => {
  const { month, now } = open()
  month.value = '2026-02'
  await nextTick()
  asked[0]!.answer('January')
  await settled()
  expect(now()).toEqual({ data: null, shown: undefined, old: false, error: '' })
  asked[1]!.answer('February')
  await settled()
  expect(now()).toMatchObject({ data: 'February', shown: '2026-02', old: false })

  month.value = '2026-03'
  await nextTick()
  month.value = '2026-04'
  await nextTick()
  asked[3]!.answer('April')
  await settled()
  asked[2]!.answer('March')
  await settled()
  expect(now()).toMatchObject({ data: 'April', shown: '2026-04', old: false })
})

import { expect, test } from 'vitest'
import { createSSRApp, h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import DatePicker from './DatePicker.vue'
import FormField from './FormField.vue'

const inField = (date: string, placeholder?: string) =>
  renderToString(createSSRApp(() => h(FormField, { label: 'Last day', hint: 'It stops then.' }, {
    default: ({ id, hintId }: { id: string; hintId?: string }) => h(DatePicker, { id, 'aria-describedby': hintId, modelValue: date, placeholder }),
  })))

const attribute = (tag: string, name: string) => tag.match(new RegExp(`\\s${name}="([^"]*)"`))?.[1]
const button = (html: string) => html.match(/<button[^>]*>/)![0]
/** The text of the elements that an attribute of the button refers to. Each must be there once. */
function referred(html: string, name: string) {
  return attribute(button(html), name)!.split(' ').map((id) => {
    const found = [...html.matchAll(/<(\w+)[^>]*>/g)].filter(([tag]) => attribute(tag, 'id') === id)
    expect(found, id).toHaveLength(1)
    const [tag, element] = found[0]!
    const inside = html.slice(found[0]!.index + tag.length).split(`</${element}>`)[0]!
    return attribute(tag, 'aria-label') ?? inside.replace(/<[^>]*>/g, '').trim()
  }).join(' ')
}

test('a date field is named by its label and its date', async () => {
  expect(referred(await inField('2026-03-31'), 'aria-labelledby')).toBe('Last day 31 Mar 2026')
})

test('without a date, the placeholder is in the name', async () => {
  expect(referred(await inField('', 'No end'), 'aria-labelledby')).toBe('Last day No end')
  expect(referred(await inField(''), 'aria-labelledby')).toBe('Last day Choose a date')
})

test('the label still points at the button, and the hint still describes it', async () => {
  const html = await inField('2026-03-31')
  expect(attribute(html.match(/<label[^>]*>/)![0], 'for')).toBe(attribute(button(html), 'id'))
  expect(referred(html, 'aria-describedby')).toBe('It stops then.')
})

test('a date field with its own label has the date in its name too', async () => {
  const html = await renderToString(createSSRApp(() => h(DatePicker, { modelValue: '2026-03-31', 'aria-label': 'From' })))
  expect(referred(html, 'aria-labelledby')).toBe('From 31 Mar 2026')
})

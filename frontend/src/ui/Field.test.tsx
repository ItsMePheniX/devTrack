import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { Field } from './Field'
import { PasswordInput } from './PasswordInput'

describe('Field', () => {
  it('labels the control with htmlFor instead of wrapping it', () => {
    render(
      <Field label="Password">
        <PasswordInput defaultValue="hunter22" />
      </Field>,
    )
    // A <label> that wraps the control gives it the label's whole text as its
    // name, so Chrome called this field "Password Show password". jsdom
    // computes names differently, so check the structure that caused it.
    const input = screen.getByLabelText('Password')
    const label = document.querySelector('label')!
    expect(label.contains(input)).toBe(false)
    expect(label.htmlFor).toBe(input.id)
    expect(label.textContent).toBe('Password')
  })

  it('keeps an id the control already has', () => {
    render(
      <Field label="Title">
        <input id="task-title" />
      </Field>,
    )
    expect(screen.getByLabelText('Title').id).toBe('task-title')
  })
})

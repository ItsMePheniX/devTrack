import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { LoginForm } from './LoginForm'

const fetchMock = vi.fn()
beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

function renderForm(onSuccess = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <LoginForm onSuccess={onSuccess} />
    </QueryClientProvider>,
  )
  return onSuccess
}

function fill() {
  fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'dev@example.test' } })
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'hunter22' } })
  fireEvent.click(screen.getByRole('button', { name: 'Log in' }))
}

describe('LoginForm', () => {
  it('calls onSuccess with the auth response', async () => {
    const body = { token: 't', expires_at: '2030-01-01T00:00:00Z', user: { id: 'u', kind: 'human', full_name: 'Dev', created_at: '' } }
    fetchMock.mockResolvedValue(new Response(JSON.stringify(body), { status: 200 }))
    const onSuccess = renderForm()
    fill()
    await waitFor(() => expect(onSuccess).toHaveBeenCalled())
    expect(onSuccess.mock.calls[0][0]).toEqual(body)
  })

  it('shows field errors from a 422', async () => {
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ error: { code: 'validation_failed', message: 'x', fields: { email: 'must be a valid email' } } }), { status: 422 }),
    )
    renderForm()
    fill()
    expect(await screen.findByText('must be a valid email')).toBeTruthy()
  })

  it('shows a general error for a 401', async () => {
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ error: { code: 'unauthorized', message: 'invalid email or password' } }), { status: 401 }),
    )
    renderForm()
    fill()
    expect((await screen.findByRole('alert')).textContent).toBe('Invalid email or password')
  })
})

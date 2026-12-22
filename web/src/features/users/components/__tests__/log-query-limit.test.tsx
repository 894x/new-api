import { zodResolver } from '@hookform/resolvers/zod'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useForm } from 'react-hook-form'
import { describe, expect, it, vi } from 'vitest'

import { Form } from '@/components/ui/form'

import {
  userFormSchema,
  USER_FORM_DEFAULT_VALUES,
  type UserFormValues,
  transformFormDataToPayload,
} from '../../lib/user-form'
import { UserLogQueryLimit } from '../user-log-query-limit'

function LimitForm(props: {
  onSave: (value: unknown) => void
  enabled?: boolean
  initialLimit?: number
  dashboard?: boolean
}) {
  const policy = {
    enabled: true,
    default_limit: 20,
    window_seconds: 1200,
    max_limit: 60000,
  }
  const form = useForm<UserFormValues>({
    resolver: zodResolver(userFormSchema),
    defaultValues: {
      ...USER_FORM_DEFAULT_VALUES,
      username: 'customer',
      ...(props.dashboard && {
        dashboard_rate_limits: { login: 1, refresh: 2, api: 3, search: 4 },
        dashboard_rate_limit_policies: {
          login: policy,
          refresh: { ...policy, default_limit: 120, window_seconds: 60 },
          api: { ...policy, default_limit: 360, window_seconds: 180 },
          search: {
            ...policy,
            default_limit: 10,
            window_seconds: 60,
            enabled: false,
          },
        },
      }),
      log_query_rate_limit: props.initialLimit ?? 0,
      log_query_rate_limit_policy: {
        enabled: props.enabled ?? true,
        default_limit: 60,
        window_seconds: 60,
        max_limit: 60000,
      },
    },
  })
  const { dirtyFields } = form.formState
  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit((values) =>
          props.onSave(
            transformFormDataToPayload(
              values,
              42,
              undefined,
              dirtyFields.dashboard_rate_limits
            )
          )
        )}
      >
        <UserLogQueryLimit />
        <button type='submit'>Save</button>
      </form>
    </Form>
  )
}

describe('User log query limit', () => {
  it('starts collapsed and preserves edits when the limits are closed and reopened by keyboard', async () => {
    const operator = userEvent.setup()
    render(<LimitForm onSave={vi.fn()} dashboard initialLimit={50} />)
    const toggle = screen.getByRole('button', { name: 'Rate limits' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()

    toggle.focus()
    await operator.keyboard('{Enter}')
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getAllByRole('spinbutton')).toHaveLength(5)
    fireEvent.change(
      screen.getByRole('spinbutton', { name: 'Log query limit' }),
      {
        target: { value: '75' },
      }
    )
    await operator.keyboard(' ')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await operator.click(toggle)
    expect(
      screen.getByRole('spinbutton', { name: 'Log query limit' })
    ).toHaveValue(75)
  })

  it('edits dashboard limits independently and restores only the selected default', async () => {
    const save = vi.fn()
    render(<LimitForm onSave={save} dashboard initialLimit={50} />)
    const toggle = screen.getByRole('button', { name: 'Rate limits' })
    fireEvent.click(toggle)
    expect(
      screen.getByRole('spinbutton', { name: 'Login rate limit' })
    ).toHaveValue(1)
    expect(
      screen.getByRole('spinbutton', { name: 'Dashboard API rate limit' })
    ).toHaveValue(3)
    expect(
      screen.getByRole('spinbutton', { name: 'Search rate limit' })
    ).toHaveValue(4)
    expect(
      screen.getByText('Global default: 120 requests / 60 seconds')
    ).toBeInTheDocument()
    expect(screen.getByText('Disabled globally')).toBeInTheDocument()
    const refresh = screen.getByRole('spinbutton', {
      name: 'Session refresh rate limit',
    })
    expect(refresh).toHaveValue(2)
    fireEvent.change(refresh, { target: { value: '150' } })
    fireEvent.click(
      screen.getByRole('button', {
        name: 'Use global default for Login rate limit',
      })
    )
    fireEvent.click(toggle)
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith(
        expect.objectContaining({
          dashboard_rate_limits: { login: 0, refresh: 150 },
          log_query_rate_limit: 50,
        })
      )
    )
  })

  it('reopens collapsed limits to show an invalid dashboard override on save', async () => {
    const save = vi.fn()
    render(<LimitForm onSave={save} dashboard />)
    const toggle = screen.getByRole('button', { name: 'Rate limits' })
    fireEvent.click(toggle)
    const input = screen.getByRole('spinbutton', { name: 'Search rate limit' })
    fireEvent.change(input, { target: { value: '60001' } })
    fireEvent.click(toggle)
    await waitFor(() =>
      expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()
    )
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(
      await screen.findByRole('spinbutton', { name: 'Search rate limit' })
    ).toHaveAttribute('aria-invalid', 'true')
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(save).not.toHaveBeenCalled()
  })

  it('saves a custom limit and restores inheritance with zero', async () => {
    const save = vi.fn()
    render(<LimitForm onSave={save} initialLimit={300} />)
    fireEvent.click(screen.getByRole('button', { name: 'Rate limits' }))
    const input = screen.getByRole('spinbutton', { name: 'Log query limit' })
    expect(input).toHaveValue(300)
    expect(
      screen.getByText('Global default: 60 requests / 60 seconds')
    ).toBeInTheDocument()
    fireEvent.change(input, { target: { value: '120' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(save).toHaveBeenLastCalledWith(
        expect.objectContaining({ id: 42, log_query_rate_limit: 120 })
      )
    )
    fireEvent.click(screen.getByRole('button', { name: 'Use global default' }))
    expect(input).toHaveValue(0)
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(save).toHaveBeenLastCalledWith(
        expect.objectContaining({ log_query_rate_limit: 0 })
      )
    )
  })

  it('rejects fractions, negative values and oversized limits before saving', async () => {
    const save = vi.fn()
    render(<LimitForm onSave={save} />)
    fireEvent.click(screen.getByRole('button', { name: 'Rate limits' }))
    for (const value of ['1.5', '-1', '60001']) {
      fireEvent.change(screen.getByRole('spinbutton'), { target: { value } })
      const form = screen.getByRole('button', { name: 'Save' }).closest('form')
      if (!form) throw new Error('Save button must belong to the limit form')
      fireEvent.submit(form)
      await waitFor(() =>
        expect(screen.getByRole('spinbutton')).toHaveAttribute(
          'aria-invalid',
          'true'
        )
      )
      expect(save).not.toHaveBeenCalled()
    }
  })

  it('allows preparing an override while explaining that the limiter is disabled globally', () => {
    render(<LimitForm onSave={vi.fn()} enabled={false} />)
    fireEvent.click(screen.getByRole('button', { name: 'Rate limits' }))
    expect(screen.getByRole('spinbutton')).toBeEnabled()
    expect(
      screen.getByText(
        'Log query limiting is disabled globally; saved overrides will apply when enabled.'
      )
    ).toBeInTheDocument()
  })
})

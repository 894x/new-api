import { zodResolver } from '@hookform/resolvers/zod'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useForm } from 'react-hook-form'
import { describe, expect, it, vi } from 'vitest'

import { Form } from '@/components/ui/form'

import { userFormSchema, type UserFormValues } from '../../lib/user-form'
import { UserStreamUsage } from '../user-stream-usage'

function CustomerForm(props: { onSubmit: (values: UserFormValues) => void }) {
  const form = useForm<UserFormValues>({
    resolver: zodResolver(userFormSchema),
    defaultValues: {
      username: 'customer',
      stream_usage: {
        merge_stream_usage_with_finish_reason: false,
        stream_usage_in_first_choice: false,
      },
    },
  })
  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit((values) => props.onSubmit(values))}>
        <UserStreamUsage />
        <button type='submit'>Save</button>
      </form>
    </Form>
  )
}

describe('Customer streaming usage', () => {
  it('enables first-choice placement when the administrator enables merging', async () => {
    const user = userEvent.setup()
    const save = vi.fn()
    render(<CustomerForm onSubmit={save} />)

    const merge = screen.getByRole('switch', {
      name: 'Include usage with finish reason',
    })
    const placement = screen.getByRole('switch', {
      name: 'Put usage inside the first choice',
    })
    expect(placement).toHaveAttribute('aria-disabled', 'true')

    merge.focus()
    await user.keyboard('[Space]')
    expect(placement).not.toHaveAttribute('aria-disabled', 'true')
    await user.tab()
    expect(placement).toHaveFocus()
    await user.keyboard('[Space]')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() =>
      expect(save).toHaveBeenCalledWith({
        username: 'customer',
        stream_usage: {
          merge_stream_usage_with_finish_reason: true,
          stream_usage_in_first_choice: true,
        },
      })
    )
  })
})

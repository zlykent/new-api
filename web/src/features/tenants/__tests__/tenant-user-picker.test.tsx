/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState, type ReactElement } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  searchOrganizationUserCandidates,
  searchProjectUserCandidates,
  searchTeamUserCandidates,
} from '../api'
import { TenantUserPicker } from '../components/tenant-user-picker'
import type { TenantUserBrief } from '../types'

vi.mock('../api', () => ({
  searchOrganizationUserCandidates: vi.fn(),
  searchProjectUserCandidates: vi.fn(),
  searchTeamUserCandidates: vi.fn(),
}))

const alice: TenantUserBrief = {
  id: 3,
  username: 'alice',
  display_name: 'Alice Admin',
  email: 'alice@example.com',
}

const bob: TenantUserBrief = {
  id: 5,
  username: 'bob',
  display_name: 'Bob Builder',
  email: 'bob@example.com',
}

function ok<T>(data: T) {
  return { success: true, message: '', data }
}

function PickerFixture(props: {
  organizationId?: number
  teamId?: number
  projectId?: number
  excludeMembers?: boolean
  excludeUserIds?: number[]
  disabled?: boolean
  initialValue?: TenantUserBrief | null
  onValueChange?: (user: TenantUserBrief | null) => void
}) {
  const [value, setValue] = useState<TenantUserBrief | null>(
    props.initialValue ?? null
  )
  return (
    <TenantUserPicker
      organizationId={props.organizationId}
      teamId={props.teamId}
      projectId={props.projectId}
      excludeMembers={props.excludeMembers}
      excludeUserIds={props.excludeUserIds}
      value={value}
      disabled={props.disabled}
      aria-label='User'
      onValueChange={(user) => {
        setValue(user)
        props.onValueChange?.(user)
      }}
    />
  )
}

function renderWithQuery(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>
  )
}

describe('TenantUserPicker', () => {
  beforeEach(() => {
    vi.mocked(searchOrganizationUserCandidates).mockReset()
    vi.mocked(searchProjectUserCandidates).mockReset()
    vi.mocked(searchTeamUserCandidates).mockReset()
  })

  it('lists organization candidates on open and fills the input after selection', async () => {
    vi.mocked(searchOrganizationUserCandidates).mockResolvedValue(
      ok([alice, bob])
    )
    const onValueChange = vi.fn()
    renderWithQuery(
      <PickerFixture organizationId={7} onValueChange={onValueChange} />
    )
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', { name: 'User' })

    await user.click(input)
    await waitFor(() =>
      expect(searchOrganizationUserCandidates).toHaveBeenCalledWith(
        7,
        '',
        false
      )
    )
    expect(
      await screen.findByRole('option', { name: /Alice Admin/ })
    ).toBeVisible()
    expect(screen.getByText('#3 · alice · alice@example.com')).toBeVisible()

    await user.click(screen.getByRole('option', { name: /Bob Builder/ }))
    await waitFor(() => expect(onValueChange).toHaveBeenCalledWith(bob))
    await waitFor(() => expect(input).toHaveValue('Bob Builder'))
    expect(input).toHaveAttribute('aria-expanded', 'false')
  })

  it('queries by the debounced keyword and shows the empty state', async () => {
    vi.mocked(searchOrganizationUserCandidates).mockImplementation(
      async (_id, keyword = '') => {
        const matches = [alice, bob].filter(
          (candidate) => keyword === '' || candidate.username.includes(keyword)
        )
        return ok(matches)
      }
    )
    renderWithQuery(<PickerFixture organizationId={7} />)
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', { name: 'User' })

    await user.click(input)
    expect(
      await screen.findByRole('option', { name: /Alice Admin/ })
    ).toBeVisible()

    await user.type(input, 'bob')
    await waitFor(
      () =>
        expect(searchOrganizationUserCandidates).toHaveBeenLastCalledWith(
          7,
          'bob',
          false
        ),
      { timeout: 3000 }
    )
    expect(
      await screen.findByRole('option', { name: /Bob Builder/ })
    ).toBeVisible()
    expect(
      screen.queryByRole('option', { name: /Alice Admin/ })
    ).not.toBeInTheDocument()

    await user.clear(input)
    await user.type(input, 'nobody')
    expect(
      await screen.findByText('No users found', {}, { timeout: 3000 })
    ).toBeVisible()
  })

  it('uses the team endpoint when scoped to a team', async () => {
    vi.mocked(searchTeamUserCandidates).mockResolvedValue(ok([bob]))
    renderWithQuery(<PickerFixture teamId={9} />)
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', { name: 'User' })

    await user.click(input)
    await waitFor(() =>
      expect(searchTeamUserCandidates).toHaveBeenCalledWith(9, '', false)
    )
    expect(
      await screen.findByRole('option', { name: /Bob Builder/ })
    ).toBeVisible()
    expect(searchOrganizationUserCandidates).not.toHaveBeenCalled()
  })

  it('uses the project endpoint and prioritizes it over team scope', async () => {
    vi.mocked(searchProjectUserCandidates).mockResolvedValue(ok([alice]))
    renderWithQuery(<PickerFixture projectId={11} teamId={9} />)
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', { name: 'User' })

    await user.click(input)
    await waitFor(() =>
      expect(searchProjectUserCandidates).toHaveBeenCalledWith(11, '', false)
    )
    expect(
      await screen.findByRole('option', { name: /Alice Admin/ })
    ).toBeVisible()
    expect(searchTeamUserCandidates).not.toHaveBeenCalled()
    expect(searchOrganizationUserCandidates).not.toHaveBeenCalled()
  })

  it('requests member exclusion and hides excluded users from candidates', async () => {
    vi.mocked(searchOrganizationUserCandidates).mockResolvedValue(
      ok([alice, bob])
    )
    renderWithQuery(
      <PickerFixture
        organizationId={7}
        excludeMembers
        excludeUserIds={[alice.id]}
      />
    )
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', { name: 'User' })

    await user.click(input)
    await waitFor(() =>
      expect(searchOrganizationUserCandidates).toHaveBeenCalledWith(7, '', true)
    )
    expect(
      await screen.findByRole('option', { name: /Bob Builder/ })
    ).toBeVisible()
    expect(
      screen.queryByRole('option', { name: /Alice Admin/ })
    ).not.toBeInTheDocument()
  })

  it('shows the selected label and blocks opening while disabled', async () => {
    renderWithQuery(
      <PickerFixture organizationId={7} disabled initialValue={alice} />
    )
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', { name: 'User' })

    expect(input).toBeDisabled()
    expect(input).toHaveValue('Alice Admin')

    await user.click(input)
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
    expect(searchOrganizationUserCandidates).not.toHaveBeenCalled()
  })
})

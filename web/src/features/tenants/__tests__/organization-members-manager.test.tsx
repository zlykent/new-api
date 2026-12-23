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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  addOrganizationMember,
  deleteOrganizationMember,
  getOrganizationMembers,
  searchOrganizationUserCandidates,
  updateOrganizationMember,
} from '../api'
import { OrganizationMembersManager } from '../components/organization-members-manager'
import type { OrganizationMemberResponse, TenantUserBrief } from '../types'

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    addOrganizationMember: vi.fn(),
    deleteOrganizationMember: vi.fn(),
    getOrganizationMembers: vi.fn(),
    searchOrganizationUserCandidates: vi.fn(),
    updateOrganizationMember: vi.fn(),
  }
})

function ok<T>(data: T) {
  return { success: true, message: '', data }
}

const existingMember: OrganizationMemberResponse = {
  id: 1,
  organization_id: 1,
  user_id: 9,
  role: 'org_admin',
  max_budget: -1,
  spend: 0,
  created_at: 1,
  user: {
    id: 9,
    username: 'orgadmin',
    display_name: 'Org Admin',
    email: 'orgadmin@example.com',
  },
}

const candidate: TenantUserBrief = {
  id: 5,
  username: 'bob',
  display_name: 'Bob Builder',
  email: 'bob@example.com',
}

function renderManager() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <OrganizationMembersManager organizationId={1} />
    </QueryClientProvider>
  )
}

describe('OrganizationMembersManager', () => {
  beforeEach(() => {
    vi.mocked(addOrganizationMember).mockReset()
    vi.mocked(deleteOrganizationMember).mockReset()
    vi.mocked(getOrganizationMembers).mockReset()
    vi.mocked(searchOrganizationUserCandidates).mockReset()
    vi.mocked(updateOrganizationMember).mockReset()
  })

  it('hides the add member form until the Add member button opens a dialog', async () => {
    vi.mocked(getOrganizationMembers).mockResolvedValue(ok([existingMember]))
    const user = userEvent.setup()
    renderManager()

    expect(await screen.findByText('Org Admin')).toBeVisible()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('combobox', { name: 'User' })
    ).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Add member' }))

    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByRole('heading', { name: 'Add member' })
    ).toBeVisible()
    expect(within(dialog).getByRole('combobox', { name: 'User' })).toBeVisible()
    expect(within(dialog).getByRole('combobox', { name: 'Role' })).toBeVisible()
    expect(
      within(dialog).getByRole('switch', { name: 'Unlimited budget' })
    ).toHaveAttribute('aria-checked', 'true')
  })

  it('adds the selected user from the dialog and closes it', async () => {
    vi.mocked(getOrganizationMembers).mockResolvedValue(ok([existingMember]))
    vi.mocked(searchOrganizationUserCandidates).mockResolvedValue(
      ok([candidate])
    )
    vi.mocked(addOrganizationMember).mockResolvedValue(ok(existingMember))
    const user = userEvent.setup()
    renderManager()

    await screen.findByText('Org Admin')
    await user.click(screen.getByRole('button', { name: 'Add member' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('combobox', { name: 'User' }))
    await user.click(await screen.findByRole('option', { name: /Bob Builder/ }))
    await user.click(within(dialog).getByRole('button', { name: 'Add member' }))

    await waitFor(() =>
      expect(addOrganizationMember).toHaveBeenCalledWith(1, {
        user_id: candidate.id,
        role: 'member',
        max_budget: -1,
      })
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
  })

  it('opens edit member in the dialog with existing values disabled and saves changes', async () => {
    vi.mocked(getOrganizationMembers).mockResolvedValue(ok([existingMember]))
    vi.mocked(updateOrganizationMember).mockResolvedValue(ok(existingMember))
    const user = userEvent.setup()
    renderManager()

    await screen.findByText('Org Admin')
    await user.click(screen.getByRole('button', { name: 'Edit' }))

    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByRole('heading', { name: 'Edit member' })
    ).toBeVisible()
    const userInput = within(dialog).getByRole('combobox', { name: 'User' })
    expect(userInput).toBeDisabled()
    expect(userInput).toHaveValue('Org Admin')

    await user.click(
      within(dialog).getByRole('button', { name: 'Save changes' })
    )

    await waitFor(() =>
      expect(updateOrganizationMember).toHaveBeenCalledWith(1, 9, {
        role: 'org_admin',
        max_budget: -1,
      })
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
  })

  it('closes without saving when cancelled and resets the form for the next add', async () => {
    vi.mocked(getOrganizationMembers).mockResolvedValue(ok([existingMember]))
    const user = userEvent.setup()
    renderManager()

    await screen.findByText('Org Admin')
    await user.click(screen.getByRole('button', { name: 'Edit' }))
    let dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(updateOrganizationMember).not.toHaveBeenCalled()

    await user.click(screen.getByRole('button', { name: 'Add member' }))
    dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByRole('heading', { name: 'Add member' })
    ).toBeVisible()
    expect(within(dialog).getByRole('combobox', { name: 'User' })).toHaveValue(
      ''
    )
  })

  it('confirms cascading cleanup before removing an organization member', async () => {
    vi.mocked(getOrganizationMembers).mockResolvedValue(ok([existingMember]))
    vi.mocked(deleteOrganizationMember).mockResolvedValue(
      ok({ removed_tokens: 2 })
    )
    const user = userEvent.setup()
    renderManager()

    await screen.findByText('Org Admin')
    await user.click(screen.getByRole('button', { name: 'Remove member' }))
    expect(
      await screen.findByText(
        'Remove Org Admin from this organization? Their team and project memberships and personal API keys in this organization will also be deleted.'
      )
    ).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Remove' }))
    await waitFor(() =>
      expect(deleteOrganizationMember).toHaveBeenCalledWith(
        1,
        existingMember.user_id
      )
    )
  })
})

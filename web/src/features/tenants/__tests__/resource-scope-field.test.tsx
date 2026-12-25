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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { getOrganizations, getProjects, getTeams } from '../api'
import { ResourceScopeField } from '../components/resource-scope-field'
import type { ResourceScopeType } from '../types'

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    getOrganizations: vi.fn(),
    getProjects: vi.fn(),
    getTeams: vi.fn(),
  }
})

function emptyPage() {
  return {
    success: true,
    data: { page: 1, page_size: 100, total: 0, items: [] },
  }
}

function StatefulScopeField(props: {
  initialScope: ResourceScopeType
  initialOwnerId: number
}) {
  const [scope, setScope] = useState<ResourceScopeType>(props.initialScope)
  const [ownerId, setOwnerId] = useState(props.initialOwnerId)
  return (
    <>
      <ResourceScopeField
        scope={scope}
        ownerId={ownerId}
        onScopeChange={setScope}
        onOwnerIdChange={setOwnerId}
        idPrefix='test-scope'
      />
      <output data-testid='scope-state'>{`${scope}:${ownerId}`}</output>
    </>
  )
}

function renderField(field: ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(<QueryClientProvider client={client}>{field}</QueryClientProvider>)
  return client
}

beforeEach(() => {
  vi.mocked(getOrganizations).mockResolvedValue(emptyPage())
  vi.mocked(getTeams).mockResolvedValue(emptyPage())
  vi.mocked(getProjects).mockResolvedValue(emptyPage())
})

afterEach(() => {
  useAuthStore.getState().auth.reset()
})

describe('resource scope field', () => {
  it('hides the organization owner selector for organization admins', async () => {
    useAuthStore.getState().auth.setUser({
      id: 9,
      username: 'org-admin',
      role: ROLE.USER,
      organization: {
        id: 5,
        name: 'acme',
        display_name: 'Acme Org',
        role: 'org_admin',
      },
    })
    const user = userEvent.setup()
    const client = renderField(
      <StatefulScopeField initialScope='team' initialOwnerId={0} />
    )

    await user.click(screen.getByRole('combobox', { name: 'Resource scope' }))
    await user.click(
      await screen.findByRole('option', { name: 'Organization' })
    )

    expect(
      screen.queryByRole('combobox', { name: 'Organization' })
    ).not.toBeInTheDocument()
    expect(screen.getByTestId('scope-state')).toHaveTextContent(
      'organization:5'
    )

    await user.click(screen.getByRole('combobox', { name: 'Resource scope' }))
    await user.click(await screen.findByRole('option', { name: 'Team' }))
    const teamOwner = await screen.findByRole('combobox', { name: 'Team' })
    expect(teamOwner).toBeEnabled()
    expect(teamOwner).toHaveValue('')
    expect(screen.getByTestId('scope-state')).toHaveTextContent('team:0')

    await user.click(screen.getByRole('combobox', { name: 'Resource scope' }))
    await user.click(
      await screen.findByRole('option', { name: 'Organization' })
    )
    expect(
      screen.queryByRole('combobox', { name: 'Organization' })
    ).not.toBeInTheDocument()
    expect(screen.getByTestId('scope-state')).toHaveTextContent(
      'organization:5'
    )
    client.clear()
  })

  it('keeps the organization owner selectable for global administrators', () => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: ROLE.SUPER_ADMIN,
    })
    const client = renderField(
      <StatefulScopeField initialScope='organization' initialOwnerId={0} />
    )

    const owner = screen.getByRole('combobox', { name: 'Organization' })
    expect(owner).toBeEnabled()
    expect(owner).toHaveValue('')
    client.clear()
  })

  it('limits global administrators to public and organization scopes', async () => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: ROLE.SUPER_ADMIN,
    })
    const user = userEvent.setup()
    const client = renderField(
      <StatefulScopeField initialScope='public' initialOwnerId={0} />
    )

    await user.click(screen.getByRole('combobox', { name: 'Resource scope' }))
    expect(await screen.findByRole('option', { name: 'Public' })).toBeVisible()
    expect(screen.getByRole('option', { name: 'Organization' })).toBeVisible()
    expect(
      screen.queryByRole('option', { name: 'Team' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('option', { name: 'Project' })
    ).not.toBeInTheDocument()

    await user.click(screen.getByRole('option', { name: 'Organization' }))
    expect(screen.getByRole('combobox', { name: 'Organization' })).toBeEnabled()
    expect(screen.getByTestId('scope-state')).toHaveTextContent(
      'organization:0'
    )
    client.clear()
  })
})

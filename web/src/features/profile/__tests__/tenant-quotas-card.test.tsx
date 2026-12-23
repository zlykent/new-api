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
import { render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { TenantQuotasCard } from '../components/tenant-quotas-card'
import type { UserTenantQuota } from '../types'

afterEach(() => vi.restoreAllMocks())

const quotas: UserTenantQuota[] = [
  {
    scope: 'organization',
    resource_id: 7,
    member_id: 11,
    name: 'acme',
    display_name: 'Acme Inc',
    role: 'member',
    quota: 500000,
    quota_out: 250000,
  },
  {
    scope: 'team',
    resource_id: 21,
    member_id: 12,
    name: 'core-team',
    display_name: 'Core Team',
    organization_id: 7,
    organization_name: 'acme',
    organization_display_name: 'Acme Inc',
    role: 'admin',
    quota: 1000000,
    quota_out: 0,
  },
  {
    scope: 'project',
    resource_id: 31,
    member_id: 13,
    name: 'mobile',
    display_name: '  ',
    team_id: 21,
    team_name: 'core-team',
    team_display_name: 'Core Team',
    organization_id: 7,
    organization_name: 'acme',
    organization_display_name: 'Acme Inc',
    role: 'member',
    quota: 100000,
    quota_out: 50000,
  },
]

describe('tenant quotas card', () => {
  it('groups personal quotas by scope and shows available and used amounts', () => {
    render(<TenantQuotasCard quotas={quotas} loading={false} />)

    expect(
      screen.getByText(
        'Available quota allocated to you in your organization, teams, and projects'
      )
    ).toBeInTheDocument()
    const organization = screen.getByRole('region', { name: 'Organization' })
    expect(within(organization).getByText('Acme Inc')).toBeInTheDocument()
    expect(within(organization).getByText('Available')).toBeInTheDocument()
    expect(within(organization).getByText('$1')).toBeInTheDocument()
    expect(within(organization).getByText('Used')).toBeInTheDocument()
    expect(within(organization).getByText('$0.5')).toBeInTheDocument()
    // 单组织不展示数量徽章。
    expect(within(organization).queryByText('1')).not.toBeInTheDocument()

    const teams = screen.getByRole('region', { name: 'Teams' })
    expect(within(teams).getByText('Core Team')).toBeInTheDocument()
    expect(
      within(teams).getByText('Organization: Acme Inc')
    ).toBeInTheDocument()
    expect(within(teams).getByText('$2')).toBeInTheDocument()
    expect(within(teams).getByText('$0')).toBeInTheDocument()

    const projects = screen.getByRole('region', { name: 'Projects' })
    expect(within(projects).getByText('mobile')).toBeInTheDocument()
    expect(
      within(projects).getByText('Team: Core Team · Organization: Acme Inc')
    ).toBeInTheDocument()
    expect(within(projects).getByText('$0.2')).toBeInTheDocument()
    expect(within(projects).getByText('$0.1')).toBeInTheDocument()
  })

  it('falls back to raw names for parent context and omits it when absent', () => {
    const fallbackQuotas: UserTenantQuota[] = [
      {
        scope: 'team',
        resource_id: 21,
        member_id: 71,
        name: 'core-team',
        display_name: 'Core Team',
        organization_name: 'acme',
        quota: 10000,
        quota_out: 0,
      },
      {
        scope: 'project',
        resource_id: 31,
        member_id: 72,
        name: 'web',
        display_name: 'Web App',
        team_name: 'core-team',
        quota: 10000,
        quota_out: 0,
      },
      {
        scope: 'team',
        resource_id: 22,
        member_id: 73,
        name: 'solo',
        quota: 10000,
        quota_out: 0,
      },
    ]

    render(<TenantQuotasCard quotas={fallbackQuotas} loading={false} />)

    const teams = screen.getByRole('region', { name: 'Teams' })
    expect(within(teams).getByText('Organization: acme')).toBeInTheDocument()
    const soloItem = within(teams)
      .getByText('solo')
      .closest('li') as HTMLElement
    expect(within(soloItem).queryByText(/Organization:/)).toBeNull()

    const projects = screen.getByRole('region', { name: 'Projects' })
    expect(within(projects).getByText('Team: core-team')).toBeInTheDocument()
  })

  it('lists every team and project when a user belongs to multiple', () => {
    const multipleQuotas: UserTenantQuota[] = [
      {
        scope: 'team',
        resource_id: 21,
        member_id: 51,
        name: 'core',
        display_name: 'Core Team',
        role: 'admin',
        quota: 1000000,
        quota_out: 0,
      },
      {
        scope: 'team',
        resource_id: 22,
        member_id: 52,
        name: 'ops',
        display_name: 'Ops Team',
        role: 'member',
        quota: 250000,
        quota_out: 100000,
      },
      {
        scope: 'project',
        resource_id: 31,
        member_id: 61,
        name: 'web',
        display_name: 'Web App',
        role: 'admin',
        quota: 500000,
        quota_out: 100000,
      },
      {
        scope: 'project',
        resource_id: 32,
        member_id: 62,
        name: 'mobile',
        display_name: 'Mobile App',
        role: 'member',
        quota: 300000,
        quota_out: 0,
      },
      {
        scope: 'project',
        resource_id: 33,
        member_id: 63,
        name: 'data',
        display_name: 'Data Pipeline',
        role: 'member',
        quota: 200000,
        quota_out: 50000,
      },
    ]

    render(<TenantQuotasCard quotas={multipleQuotas} loading={false} />)

    const teams = screen.getByRole('region', { name: 'Teams' })
    expect(within(teams).getByText('2')).toBeInTheDocument()
    expect(within(teams).getAllByRole('listitem')).toHaveLength(2)
    expect(within(teams).getByText('Core Team')).toBeInTheDocument()
    expect(within(teams).getByText('Ops Team')).toBeInTheDocument()
    expect(within(teams).getByText('$2')).toBeInTheDocument()
    expect(within(teams).getByText('$0.5')).toBeInTheDocument()
    expect(within(teams).getByText('$0.2')).toBeInTheDocument()

    const projects = screen.getByRole('region', { name: 'Projects' })
    expect(within(projects).getByText('3')).toBeInTheDocument()
    expect(within(projects).getAllByRole('listitem')).toHaveLength(3)
    expect(within(projects).getByText('Web App')).toBeInTheDocument()
    expect(within(projects).getByText('Mobile App')).toBeInTheDocument()
    expect(within(projects).getByText('Data Pipeline')).toBeInTheDocument()
    expect(within(projects).getByText('$1')).toBeInTheDocument()
    expect(within(projects).getByText('$0.6')).toBeInTheDocument()
    expect(within(projects).getByText('$0.4')).toBeInTheDocument()
  })

  it('renders only the scopes that have allocated quota', () => {
    render(<TenantQuotasCard quotas={[quotas[1]]} loading={false} />)

    expect(screen.getByRole('region', { name: 'Teams' })).toBeVisible()
    expect(
      screen.queryByRole('region', { name: 'Organization' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('region', { name: 'Projects' })
    ).not.toBeInTheDocument()
  })

  it('renders nothing when the user has no tenant quota', () => {
    const { container } = render(
      <TenantQuotasCard quotas={[]} loading={false} />
    )
    expect(container).toBeEmptyDOMElement()
  })

  it('shows the card skeleton instead of quota balances while loading', () => {
    const { container } = render(<TenantQuotasCard quotas={quotas} loading />)
    expect(
      container.querySelector('[data-slot="skeleton"]')
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('region', { name: 'Organization' })
    ).not.toBeInTheDocument()
    expect(screen.queryByText('Acme Inc')).not.toBeInTheDocument()
  })
})

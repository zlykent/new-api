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
import {
  QueryClient,
  QueryClientProvider,
  useIsFetching,
} from '@tanstack/react-query'
import type { Row } from '@tanstack/react-table'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { toast } from 'sonner'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { createAppQueryClient } from '@/lib/query-client'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { DataTableRowActions } from '../components/data-table-row-actions'
import { SubscriptionsMutateDrawer } from '../components/subscriptions-mutate-drawer'
import {
  SubscriptionsProvider,
  useSubscriptions,
} from '../components/subscriptions-provider'
import type { PlanRecord } from '../types'

type MockableApi = {
  get: (url: string, config?: unknown) => Promise<{ data: unknown }>
}

const apiClient = api as unknown as MockableApi
const originalGet = apiClient.get

const emptyPage = {
  success: true,
  data: { page: 1, page_size: 100, total: 0, items: [] },
}

function mockGet(
  override?: (
    url: string
  ) => Promise<{ data: unknown }> | { data: unknown } | undefined
) {
  const requestedUrls: string[] = []
  apiClient.get = async (url) => {
    requestedUrls.push(url)
    const custom = override?.(url)
    if (custom) return custom
    if (url === '/api/user/topup/info') {
      return {
        data: {
          success: true,
          data: { payment_compliance_confirmed: true },
        },
      }
    }
    if (url === '/api/group') {
      return { data: { success: true, data: ['default'] } }
    }
    if (url === '/api/option/waffo-pancake/subscription-product-options') {
      return {
        data: {
          success: true,
          message: 'success',
          data: {
            store_id: 'store-1',
            products: [{ id: 'PROD_1', name: 'Starter', status: 'active' }],
          },
        },
      }
    }
    if (url === '/api/option/') {
      return { data: { success: true, data: [] } }
    }
    return { data: emptyPage }
  }
  return requestedUrls
}

function organizationAdmin() {
  return {
    id: 9,
    username: 'org-admin',
    role: ROLE.USER,
    organization: {
      id: 5,
      name: 'acme',
      display_name: 'Acme Org',
      role: 'org_admin',
    },
  }
}

function organizationPlan(): PlanRecord {
  return {
    plan: {
      id: 7,
      title: 'Org Plan',
      price_amount: 9.9,
      currency: 'USD',
      duration_unit: 'month',
      duration_value: 1,
      quota_reset_period: 'never',
      enabled: true,
      sort_order: 0,
      max_purchase_per_user: 0,
      total_amount: 0,
      allow_balance_pay: false,
      allow_wallet_overflow: false,
      owner_scope: 'organization',
      owner_id: 5,
    },
  }
}

function ComplianceProbe() {
  const { complianceConfirmed } = useSubscriptions()
  const fetching = useIsFetching()
  return (
    <>
      <output data-testid='compliance'>{String(complianceConfirmed)}</output>
      <output data-testid='fetching'>{String(fetching)}</output>
    </>
  )
}

function renderProvider(
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
) {
  render(
    <QueryClientProvider client={client}>
      <SubscriptionsProvider>
        <ComplianceProbe />
      </SubscriptionsProvider>
    </QueryClientProvider>
  )
  return client
}

function renderDrawer() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SubscriptionsProvider>
        <SubscriptionsMutateDrawer open onOpenChange={() => undefined} />
      </SubscriptionsProvider>
    </QueryClientProvider>
  )
  return client
}

function renderRowActions(record: PlanRecord) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const row = { original: record } as unknown as Row<PlanRecord>
  render(
    <QueryClientProvider client={client}>
      <SubscriptionsProvider>
        <DataTableRowActions row={row} />
      </SubscriptionsProvider>
    </QueryClientProvider>
  )
  return client
}

afterEach(() => {
  apiClient.get = originalGet
  toast.dismiss()
  localStorage.clear()
  useAuthStore.getState().auth.reset()
})

describe('subscription management permissions', () => {
  it('reads compliance from the user topup info endpoint instead of root-only system options', async () => {
    const requestedUrls = mockGet()
    const client = renderProvider()

    await waitFor(() =>
      expect(screen.getByTestId('compliance')).toHaveTextContent('true')
    )
    expect(requestedUrls).toContain('/api/user/topup/info')
    expect(requestedUrls).not.toContain('/api/option/')
    client.clear()
  })

  it('does not toast a global error when the compliance lookup fails', async () => {
    const errorToast = vi.spyOn(toast, 'error')
    const requestedUrls = mockGet((url) => {
      if (url !== '/api/user/topup/info') return undefined
      throw Object.assign(new Error('Unauthorized, insufficient privileges'), {
        isAxiosError: true,
        response: {
          status: 403,
          data: { message: 'Unauthorized, insufficient privileges' },
        },
      })
    })
    const client = renderProvider(createAppQueryClient())

    await waitFor(() => expect(requestedUrls).toContain('/api/user/topup/info'))
    await waitFor(() =>
      expect(screen.getByTestId('fetching')).toHaveTextContent('0')
    )
    expect(screen.getByTestId('compliance')).toHaveTextContent('false')
    expect(errorToast).not.toHaveBeenCalled()
    expect(requestedUrls).not.toContain('/api/option/')
    client.clear()
  })

  it('opens the plan drawer for organization admins without requesting root-only Waffo options', async () => {
    useAuthStore.getState().auth.setUser(organizationAdmin())
    const requestedUrls = mockGet()
    const client = renderDrawer()

    const productInput = await screen.findByLabelText(
      'Waffo Pancake Product ID'
    )
    expect(productInput.tagName).toBe('INPUT')
    fireEvent.change(productInput, { target: { value: 'PROD_9' } })
    expect(productInput).toHaveValue('PROD_9')
    expect(requestedUrls).not.toContain(
      '/api/option/waffo-pancake/subscription-product-options'
    )
    expect(
      screen.queryByRole('button', { name: '+ Create' })
    ).not.toBeInTheDocument()
    client.clear()
  })

  it('keeps the Waffo product catalog and create action for the root admin', async () => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: ROLE.SUPER_ADMIN,
    })
    const requestedUrls = mockGet()
    const client = renderDrawer()

    expect(
      await screen.findByRole('button', { name: '+ Create' })
    ).toBeInTheDocument()
    expect(requestedUrls).toContain(
      '/api/option/waffo-pancake/subscription-product-options'
    )
    client.clear()
  })

  it('hides plan quota reset from organization admins', async () => {
    useAuthStore.getState().auth.setUser(organizationAdmin())
    mockGet()
    const client = renderRowActions(organizationPlan())

    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Edit' })).toBeEnabled()
    )
    expect(
      screen.queryByRole('button', { name: 'Reset subscription quota' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Disable' })).toBeEnabled()
    client.clear()
  })

  it('keeps plan quota reset available for global administrators', async () => {
    useAuthStore.getState().auth.setUser({
      id: 2,
      username: 'admin',
      role: ROLE.ADMIN,
    })
    mockGet()
    const client = renderRowActions({
      plan: { ...organizationPlan().plan, owner_scope: 'public', owner_id: 0 },
    })

    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Edit' })).toBeEnabled()
    )
    expect(
      screen.getByRole('button', { name: 'Reset subscription quota' })
    ).toBeEnabled()
    client.clear()
  })
})

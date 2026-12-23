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
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'

import type { ApiKey } from '../../types'

// RelatedPolicyLink 仅在 root 视角渲染并依赖路由上下文，本测试不挂载路由。
vi.mock(
  '@/features/system-settings/request-policies/related-policy-link',
  () => ({
    RelatedPolicyLink: () => null,
  })
)

const { createInstance } = await import('i18next')
const { I18nextProvider, initReactI18next } = await import('react-i18next')
const { QueryClient, QueryClientProvider } =
  await import('@tanstack/react-query')
const { api } = await import('@/lib/api')
const { ROLE } = await import('@/lib/roles')
const { useAuthStore } = await import('@/stores/auth-store')
const { ApiKeysProvider } = await import('../api-keys-provider')
const { ApiKeysMutateDrawer } = await import('../api-keys-mutate-drawer')

const i18n = createInstance()
await i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { translation: {} } },
})

type ApiMethod = (url: string, data?: unknown) => Promise<{ data: unknown }>
type MockableApi = {
  get: ApiMethod
  post: ApiMethod
}
type RenderedDrawer = {
  queryClient: InstanceType<typeof QueryClient>
}

const apiClient = api as unknown as MockableApi
const originalGet = apiClient.get
const originalPost = apiClient.post
let renderedDrawer: RenderedDrawer | null = null

function installApiFixtures(
  createdPayloads: Array<Record<string, unknown>>,
  fixtures: {
    teams?: Array<{
      id: number
      name: string
      display_name?: string
      organization_id?: number
      organization_name?: string
    }>
    projects?: Array<{ id: number; name: string; display_name?: string }>
  } = {}
) {
  const teams = fixtures.teams ?? []
  const projects = fixtures.projects ?? []
  apiClient.get = async (url) => {
    if (url.startsWith('/api/project/')) {
      return {
        data: {
          success: true,
          data: {
            items: projects,
            total: projects.length,
            page: 1,
            page_size: 100,
          },
        },
      }
    }
    switch (url) {
      case '/api/status':
        return { data: { data: { default_use_auto_group: true } } }
      case '/api/user/models':
        return { data: { success: true, data: [] } }
      case '/api/user/self/groups':
        return {
          data: {
            success: true,
            data: {
              auto: { desc: 'Automatic routing', ratio: 'auto' },
              default: { desc: 'Standard access', ratio: 1 },
              vip: { desc: 'Priority access', ratio: 2 },
            },
          },
        }
      case '/api/token/auto-groups':
        return {
          data: {
            success: true,
            data: { groups: ['vip', 'default'], max_count: 3 },
          },
        }
      case '/api/team/?p=1&page_size=100':
        return {
          data: {
            success: true,
            data: {
              items: teams,
              total: teams.length,
              page: 1,
              page_size: 100,
            },
          },
        }
      default:
        throw new Error(`Unexpected GET ${url}`)
    }
  }
  apiClient.post = async (url, data) => {
    expect(url).toBe('/api/token/')
    expect(data && typeof data === 'object').toBeTruthy()
    createdPayloads.push(data as Record<string, unknown>)
    return { data: { success: true, data: {} } }
  }
}

async function renderCreateDrawer(): Promise<void> {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const freshAt = Date.now() + 60_000
  queryClient.setQueryData(
    ['status'],
    { default_use_auto_group: true },
    { updatedAt: freshAt }
  )
  queryClient.setQueryData(
    ['user-models'],
    { success: true, data: [] },
    { updatedAt: freshAt }
  )
  queryClient.setQueryData(
    ['user-groups'],
    {
      success: true,
      data: {
        auto: { desc: 'Automatic routing', ratio: 'auto' },
        default: { desc: 'Standard access', ratio: 1 },
        vip: { desc: 'Priority access', ratio: 2 },
      },
    },
    { updatedAt: freshAt }
  )
  queryClient.setQueryData(
    ['token-auto-groups'],
    {
      success: true,
      data: { groups: ['vip', 'default'], max_count: 3 },
    },
    { updatedAt: freshAt }
  )
  renderedDrawer = { queryClient }

  render(
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>
        <ApiKeysProvider>
          <ApiKeysMutateDrawer open onOpenChange={() => undefined} />
        </ApiKeysProvider>
      </I18nextProvider>
    </QueryClientProvider>
  )
  await waitFor(
    () => {
      const saveButton = findButton('Save changes', false)
      expect(saveButton).toBeEnabled()
    },
    { timeout: 1500 }
  )
}

function findButton(text: string, required: true): HTMLButtonElement
function findButton(text: string, required: false): HTMLButtonElement | null
function findButton(text: string, required = true): HTMLButtonElement | null {
  const button = screen
    .queryAllByRole<HTMLButtonElement>('button')
    .find((candidate) => candidate.textContent?.includes(text))
  if (required && !button) {
    throw new Error(`Expected button containing "${text}"`)
  }
  return button ?? null
}

function getControlByLabel(labelText: 'Name' | 'Quantity'): HTMLInputElement
function getControlByLabel(labelText: 'Group'): HTMLButtonElement
function getControlByLabel(labelText: 'Auto group order'): HTMLElement
function getControlByLabel(labelText: string): HTMLElement {
  const label = [...document.querySelectorAll<HTMLLabelElement>('label')].find(
    (candidate) => candidate.textContent?.trim() === labelText
  )
  if (!label) {
    throw new Error(`Expected label "${labelText}"`)
  }

  const control =
    label.control ??
    label
      .closest('[data-slot="form-item"]')
      ?.querySelector<HTMLElement>(
        '[data-slot="form-control"], input, textarea, button[role="combobox"], [role="group"]'
      )
  if (!control) {
    throw new Error(`Expected control for label "${labelText}"`)
  }
  return control
}

function changeInput(input: HTMLInputElement, value: string): void {
  fireEvent.input(input, { target: { value } })
}

function selectComboboxOption(
  trigger: HTMLButtonElement,
  optionDescription: string
): void {
  fireEvent.click(trigger)
  const option = [
    ...document.querySelectorAll<HTMLElement>('[data-slot="command-item"]'),
  ].find((candidate) => candidate.textContent?.includes(optionDescription))
  if (!option) {
    throw new Error(`Expected option containing "${optionDescription}"`)
  }
  fireEvent.click(option)
}

afterEach(() => {
  // Unmount before restoring the real HTTP client, otherwise clearing the
  // query cache while observers are still mounted triggers refetches that
  // reach the real backend and leak 401 responses into the next test.
  cleanup()
  apiClient.get = originalGet
  apiClient.post = originalPost
  useAuthStore.getState().auth.setUser(null)
  localStorage.clear()
  if (renderedDrawer) {
    renderedDrawer.queryClient.clear()
    renderedDrawer = null
  }
})

describe('API keys mutate drawer Auto group integration', () => {
  test('inherits the root Auto order and sends an empty override for every batch-created key', async () => {
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads)
    await renderCreateDrawer()

    const groupTrigger = getControlByLabel('Group')
    expect(groupTrigger.textContent?.includes('auto')).toBe(true)
    expect(
      document.body.textContent?.includes(
        'Using the complete global Auto order (2 groups)'
      )
    ).toBe(true)
    expect(
      [
        ...document.querySelectorAll('[data-slot="global-auto-order-name"]'),
      ].map((item) => item.textContent)
    ).toEqual(['vip', 'default'])
    expect(findButton('Restore global Auto', true).disabled).toBe(true)

    changeInput(getControlByLabel('Name'), 'batch')
    changeInput(getControlByLabel('Quantity'), '2')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(2))

    expect(createdPayloads.length).toBe(2)
    expect(createdPayloads[0]?.name).toBe('batch')
    for (const payload of createdPayloads) {
      expect(payload.group).toBe('auto')
      expect(payload.auto_groups).toEqual([])
      expect(payload.cross_group_retry).toBe(true)
    }
  })

  test('preserves an unsaved custom order and mode after Auto to ordinary to Auto changes', async () => {
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads)
    await renderCreateDrawer()

    const autoOrderControl = getControlByLabel('Auto group order')
    const addGroupTrigger = autoOrderControl.querySelector<HTMLButtonElement>(
      'button[role="combobox"]'
    )
    if (!addGroupTrigger) {
      throw new Error('Expected Auto group order combobox')
    }
    selectComboboxOption(addGroupTrigger, 'Priority access')

    expect(
      document.querySelector('button[aria-label="Remove vip"]')
    ).toBeTruthy()
    expect(document.body.textContent?.includes('1 / 3 groups selected')).toBe(
      true
    )
    expect(findButton('Restore global Auto', true).disabled).toBe(false)

    const groupTrigger = getControlByLabel('Group')
    selectComboboxOption(groupTrigger, 'Standard access')
    expect(document.querySelector('button[aria-label="Remove vip"]')).toBe(null)
    selectComboboxOption(groupTrigger, 'Automatic routing')

    expect(
      document.querySelector('button[aria-label="Remove vip"]')
    ).toBeTruthy()
    expect(document.body.textContent?.includes('1 / 3 groups selected')).toBe(
      true
    )
    expect(findButton('Restore global Auto', true).disabled).toBe(false)

    changeInput(getControlByLabel('Name'), 'custom')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]?.auto_groups).toEqual(['vip'])
  })
})

describe('API key expiry across editing sessions', () => {
  test.each(['close', 'save'] as const)(
    'keeps an uncached key non-expiring after %s of a key with an expiry',
    async (finish) => {
      installApiFixtures([])
      const first: ApiKey = {
        id: 1,
        name: 'expiring',
        key: '',
        status: 1,
        remain_quota: 0,
        used_quota: 0,
        unlimited_quota: true,
        expired_time: 2000000000,
        created_time: 1,
        accessed_time: 0,
        group: 'default',
        auto_groups: [],
        cross_group_retry: false,
        model_limits_enabled: false,
        model_limits: '',
        allow_ips: '',
        allow_user_quota_query: true,
      }
      const second = { ...first, id: 2, name: 'non-expiring', expired_time: -1 }
      let resolveDetail!: (value: { data: unknown }) => void
      const detail = new Promise<{ data: unknown }>((resolve) => {
        resolveDetail = resolve
      })
      const getFixture = apiClient.get
      const get = vi.spyOn(apiClient, 'get').mockImplementation((url) => {
        if (url === '/api/token/1') {
          return Promise.resolve({ data: { success: true, data: first } })
        }
        if (url === '/api/token/2') return detail
        return getFixture(url)
      })
      const put = vi
        .spyOn(api, 'put')
        .mockResolvedValue({ data: { success: true } })
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false } },
      })
      renderedDrawer = { queryClient }
      const close = vi.fn()
      const tree = (currentRow: ApiKey, open: boolean) => (
        <QueryClientProvider client={queryClient}>
          <I18nextProvider i18n={i18n}>
            <ApiKeysProvider>
              <ApiKeysMutateDrawer
                open={open}
                currentRow={currentRow}
                onOpenChange={close}
              />
            </ApiKeysProvider>
          </I18nextProvider>
        </QueryClientProvider>
      )
      const view = render(tree(first, true))
      await waitFor(() =>
        expect(findButton('Save changes', true)).toBeEnabled()
      )
      await waitFor(() => expect(screen.getByLabelText('Time')).toBeEnabled())

      if (finish === 'save') {
        fireEvent.click(findButton('Save changes', true))
        await waitFor(() => expect(put).toHaveBeenCalled())
        expect(put.mock.calls[0][1]).toMatchObject({
          id: 1,
          expired_time: 2000000000,
        })
      } else {
        fireEvent.click(screen.getAllByRole('button', { name: 'Close' })[0])
      }
      await waitFor(() => expect(close.mock.calls[0]?.[0]).toBe(false))
      view.rerender(tree(first, false))
      await waitFor(() =>
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
      )
      view.rerender(tree(second, true))
      await waitFor(() => expect(get).toHaveBeenCalledWith('/api/token/2'))
      expect(findButton('Save changes', true)).toBeDisabled()
      await act(async () =>
        resolveDetail({ data: { success: true, data: second } })
      )
      await waitFor(() =>
        expect(findButton('Save changes', true)).toBeEnabled()
      )
      expect(
        screen.getByRole('button', { name: 'Never expires' })
      ).toBeVisible()
      expect(screen.getByLabelText('Time')).toBeDisabled()
      fireEvent.click(findButton('Save changes', true))
      await waitFor(() =>
        expect(put).toHaveBeenLastCalledWith(
          '/api/token/',
          expect.objectContaining({ id: 2, expired_time: -1 })
        )
      )
    }
  )

  test.each(['Never', 'Clear'])(
    'submits a non-expiring key when its date is cleared with %s',
    async (action) => {
      const payloads: Array<Record<string, unknown>> = []
      installApiFixtures(payloads)
      await renderCreateDrawer()
      changeInput(getControlByLabel('Name'), 'no-expiry')
      fireEvent.click(screen.getByRole('button', { name: '1 Month' }))
      expect(screen.getByLabelText('Time')).toBeEnabled()
      fireEvent.click(screen.getByRole('button', { name: action }))
      expect(
        screen.getByRole('button', { name: 'Never expires' })
      ).toBeVisible()
      expect(screen.getByLabelText('Time')).toBeDisabled()
      fireEvent.click(findButton('Save changes', true))
      await waitFor(() => expect(payloads).toHaveLength(1))
      expect(payloads[0]?.expired_time).toBe(-1)
    }
  )
})

describe('API keys mutate drawer user quota query switch', () => {
  test('sends false for a new key after the switch, which starts on, is turned off', async () => {
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads)
    await renderCreateDrawer()

    fireEvent.click(findButton('Advanced Settings', true))
    const quotaQuerySwitch = await screen.findByRole('switch', {
      name: 'Allow querying user quota',
    })
    expect(quotaQuerySwitch).toBeChecked()
    fireEvent.click(quotaQuerySwitch)
    expect(quotaQuerySwitch).not.toBeChecked()

    changeInput(getControlByLabel('Name'), 'no-user-quota')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]?.allow_user_quota_query).toBe(false)
  })
})

describe('API keys mutate drawer ownership', () => {
  const teamFixtures = {
    teams: [{ id: 5, name: 'core', display_name: 'Core Team' }],
    projects: [{ id: 9, name: 'alpha', display_name: 'Alpha Project' }],
  }

  test('defaults new personal keys to personal balance without tenant selectors', async () => {
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads, teamFixtures)
    await renderCreateDrawer()

    expect(
      screen.queryByRole('combobox', { name: 'Organization' })
    ).not.toBeInTheDocument()
    expect(
      await screen.findByRole('radio', { name: /Personal account/ })
    ).toBeChecked()
    expect(
      screen.getByRole('radio', { name: /Service account/ })
    ).not.toBeChecked()
    expect(
      screen.getByRole('radio', { name: /Personal balance/ })
    ).toBeChecked()
    expect(
      screen.getByRole('radio', { name: /Allocated quota/ })
    ).not.toBeChecked()
    expect(
      screen.queryByRole('combobox', { name: 'Team' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('combobox', { name: 'Project' })
    ).not.toBeInTheDocument()

    changeInput(getControlByLabel('Name'), 'personal-key')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]).toMatchObject({
      name: 'personal-key',
      organization_id: 0,
      team_id: 0,
      project_id: 0,
      is_service_account: false,
      allow_user_quota_query: true,
    })
  })

  test('submits the implicit organization for an allocated personal key without a team', async () => {
    useAuthStore.getState().auth.setUser({
      id: 9,
      username: 'member',
      role: ROLE.USER,
      organization: {
        id: 11,
        name: 'acme',
        display_name: 'Acme Org',
        role: 'member',
      },
    })
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads)
    await renderCreateDrawer()

    expect(
      await screen.findByRole('radio', { name: /Allocated quota/ })
    ).toBeChecked()
    expect(screen.getByRole('combobox', { name: 'Team' })).toHaveValue(
      'Personal'
    )

    changeInput(getControlByLabel('Name'), 'org-member-key')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]).toMatchObject({
      name: 'org-member-key',
      organization_id: 11,
      team_id: 0,
      project_id: 0,
      is_service_account: false,
      allow_user_quota_query: true,
    })
  })

  test('creates a personal balance key for an organization member without tenant bindings', async () => {
    const user = userEvent.setup()
    useAuthStore.getState().auth.setUser({
      id: 9,
      username: 'member',
      role: ROLE.USER,
      organization: {
        id: 11,
        name: 'acme',
        display_name: 'Acme Org',
        role: 'member',
      },
    })
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads, teamFixtures)
    await renderCreateDrawer()

    expect(
      await screen.findByRole('radio', { name: /Allocated quota/ })
    ).toBeChecked()
    await user.click(screen.getByRole('radio', { name: /Personal balance/ }))
    expect(
      screen.queryByRole('combobox', { name: 'Team' })
    ).not.toBeInTheDocument()

    changeInput(getControlByLabel('Name'), 'recharged-key')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]).toMatchObject({
      name: 'recharged-key',
      organization_id: 0,
      team_id: 0,
      project_id: 0,
      is_service_account: false,
    })
  })

  test('creates a project-scoped allocated key for a personal account', async () => {
    const user = userEvent.setup()
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads, teamFixtures)
    await renderCreateDrawer()

    await user.click(
      await screen.findByRole('radio', { name: /Allocated quota/ })
    )
    await user.click(await screen.findByRole('combobox', { name: 'Team' }))
    await user.click(await screen.findByRole('option', { name: 'Core Team' }))
    await user.click(screen.getByRole('combobox', { name: 'Project' }))
    await user.click(
      await screen.findByRole('option', { name: 'Alpha Project' })
    )

    changeInput(getControlByLabel('Name'), 'team-key')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]).toMatchObject({
      name: 'team-key',
      organization_id: 0,
      team_id: 5,
      project_id: 9,
      is_service_account: false,
      allow_user_quota_query: true,
    })
  })

  test('rejects an allocated personal key without an organization or team', async () => {
    const user = userEvent.setup()
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads, teamFixtures)
    await renderCreateDrawer()

    await user.click(
      await screen.findByRole('radio', { name: /Allocated quota/ })
    )
    changeInput(getControlByLabel('Name'), 'unowned-allocated-key')
    fireEvent.click(findButton('Save changes', true))

    expect(
      await screen.findByText(
        'Allocated quota requires an organization or team'
      )
    ).toBeVisible()
    expect(createdPayloads).toHaveLength(0)
  })

  test('turns off and disables user quota query for a team service account key without a project', async () => {
    const user = userEvent.setup()
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads, teamFixtures)
    await renderCreateDrawer()

    const serviceAccountRadio = await screen.findByRole('radio', {
      name: /Service account/,
    })
    await user.click(serviceAccountRadio)
    expect(serviceAccountRadio).toBeChecked()
    expect(screen.getByRole('combobox', { name: 'Team' })).toHaveValue(
      'No team'
    )

    await user.click(screen.getByRole('combobox', { name: 'Team' }))
    await user.click(await screen.findByRole('option', { name: 'Core Team' }))
    expect(
      await screen.findByText(
        'Service account keys belong to the team instead of your personal account. Only team admins can create them.'
      )
    ).toBeVisible()

    fireEvent.click(findButton('Advanced Settings', true))
    const quotaQuerySwitch = await screen.findByRole('switch', {
      name: 'Allow querying user quota',
    })
    expect(quotaQuerySwitch).toHaveAttribute('aria-disabled', 'true')
    expect(quotaQuerySwitch).not.toBeChecked()

    changeInput(getControlByLabel('Name'), 'service-key')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]).toMatchObject({
      name: 'service-key',
      organization_id: 0,
      team_id: 5,
      project_id: 0,
      is_service_account: true,
      allow_user_quota_query: false,
    })
  })

  test('creates an organization service account key when no team or project is selected', async () => {
    const user = userEvent.setup()
    useAuthStore.getState().auth.setUser({
      id: 9,
      username: 'orgadmin',
      role: ROLE.USER,
      organization: {
        id: 11,
        name: 'acme',
        display_name: 'Acme Org',
        role: 'org_admin',
      },
    })
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads, {
      teams: [
        {
          id: 5,
          name: 'core',
          display_name: 'Core Team',
          organization_id: 11,
          organization_name: 'Acme Org',
        },
      ],
    })
    await renderCreateDrawer()

    await user.click(
      await screen.findByRole('radio', { name: /Service account/ })
    )
    expect(
      await screen.findByText(
        'Service account keys belong to the organization instead of your personal account. Only organization admins can create them.'
      )
    ).toBeVisible()
    expect(screen.getByRole('combobox', { name: 'Team' })).toHaveValue(
      'No team'
    )

    changeInput(getControlByLabel('Name'), 'org-sa-key')
    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(createdPayloads).toHaveLength(1))
    expect(createdPayloads[0]).toMatchObject({
      name: 'org-sa-key',
      organization_id: 11,
      team_id: 0,
      project_id: 0,
      is_service_account: true,
      allow_user_quota_query: false,
    })
  })

  test('rejects a service account key without a team or organization', async () => {
    const user = userEvent.setup()
    const createdPayloads: Array<Record<string, unknown>> = []
    installApiFixtures(createdPayloads)
    await renderCreateDrawer()

    await user.click(
      await screen.findByRole('radio', { name: /Service account/ })
    )
    changeInput(getControlByLabel('Name'), 'unowned-sa-key')
    fireEvent.click(findButton('Save changes', true))

    expect(
      await screen.findByText(
        'A service account key requires a team or organization'
      )
    ).toBeVisible()
    expect(createdPayloads).toHaveLength(0)
  })

  test('keeps account type and team read-only when editing a service account team key', async () => {
    installApiFixtures([], teamFixtures)
    const storedKey: ApiKey = {
      id: 3,
      name: 'team-sa',
      key: '',
      status: 1,
      remain_quota: 0,
      used_quota: 0,
      unlimited_quota: true,
      expired_time: -1,
      created_time: 1,
      accessed_time: 0,
      group: 'default',
      auto_groups: [],
      cross_group_retry: false,
      model_limits_enabled: false,
      model_limits: '',
      allow_ips: '',
      allow_user_quota_query: false,
      organization_id: 0,
      team_id: 5,
      project_id: 0,
      is_service_account: true,
    }
    const getFixture = apiClient.get
    vi.spyOn(apiClient, 'get').mockImplementation((url) => {
      if (url === '/api/token/3') {
        return Promise.resolve({ data: { success: true, data: storedKey } })
      }
      return getFixture(url)
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    renderedDrawer = { queryClient }
    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <ApiKeysProvider>
            <ApiKeysMutateDrawer
              open
              currentRow={storedKey}
              onOpenChange={() => undefined}
            />
          </ApiKeysProvider>
        </I18nextProvider>
      </QueryClientProvider>
    )
    await waitFor(() => expect(findButton('Save changes', true)).toBeEnabled())

    const serviceRadio = await screen.findByRole('radio', {
      name: /Service account/,
    })
    const personalRadio = screen.getByRole('radio', {
      name: /Personal account/,
    })
    expect(serviceRadio).toBeChecked()
    expect(personalRadio).not.toBeChecked()
    expect(serviceRadio).toHaveAttribute('aria-disabled', 'true')
    expect(personalRadio).toHaveAttribute('aria-disabled', 'true')
    const teamCombobox = screen.getByRole('combobox', { name: 'Team' })
    expect(teamCombobox).toBeDisabled()
    await waitFor(() => expect(teamCombobox).toHaveValue('Core Team'))
    expect(screen.getByRole('combobox', { name: 'Project' })).toBeEnabled()

    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(put).toHaveBeenCalled())
    expect(put.mock.calls[0][1]).toMatchObject({
      id: 3,
      organization_id: 0,
      team_id: 5,
      project_id: 0,
      is_service_account: true,
      allow_user_quota_query: false,
    })
  })

  test('keeps quota source read-only when editing a personal balance key', async () => {
    installApiFixtures([], teamFixtures)
    const storedKey: ApiKey = {
      id: 4,
      name: 'recharged',
      key: '',
      status: 1,
      remain_quota: 0,
      used_quota: 0,
      unlimited_quota: true,
      expired_time: -1,
      created_time: 1,
      accessed_time: 0,
      group: 'default',
      auto_groups: [],
      cross_group_retry: false,
      model_limits_enabled: false,
      model_limits: '',
      allow_ips: '',
      allow_user_quota_query: true,
      organization_id: 0,
      team_id: 0,
      project_id: 0,
      is_service_account: false,
    }
    const getFixture = apiClient.get
    vi.spyOn(apiClient, 'get').mockImplementation((url) => {
      if (url === '/api/token/4') {
        return Promise.resolve({ data: { success: true, data: storedKey } })
      }
      return getFixture(url)
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    renderedDrawer = { queryClient }
    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <ApiKeysProvider>
            <ApiKeysMutateDrawer
              open
              currentRow={storedKey}
              onOpenChange={() => undefined}
            />
          </ApiKeysProvider>
        </I18nextProvider>
      </QueryClientProvider>
    )
    await waitFor(() => expect(findButton('Save changes', true)).toBeEnabled())

    const personalBalanceRadio = await screen.findByRole('radio', {
      name: /Personal balance/,
    })
    expect(personalBalanceRadio).toBeChecked()
    expect(personalBalanceRadio).toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.getByRole('radio', { name: /Allocated quota/ })
    ).toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.queryByRole('combobox', { name: 'Team' })
    ).not.toBeInTheDocument()

    fireEvent.click(findButton('Save changes', true))
    await waitFor(() => expect(put).toHaveBeenCalled())
    expect(put.mock.calls[0][1]).toMatchObject({
      id: 4,
      organization_id: 0,
      team_id: 0,
      project_id: 0,
      is_service_account: false,
    })
  })
})

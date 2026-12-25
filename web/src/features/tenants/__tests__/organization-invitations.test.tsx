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
  createOrganizationInvitation,
  getOrganizationInvitations,
  revokeOrganizationInvitation,
} from '../api'
import { OrganizationInvitationsDialog } from '../components/organization-invitations-dialog'
import {
  buildOrganizationInvitationPayload,
  getInvitationExpiryMaxValue,
  getOrganizationInvitationLink,
  getOrganizationInvitationStatus,
  MAX_ORGANIZATION_INVITATION_EXPIRY_MINUTES,
  MAX_ORGANIZATION_INVITATION_USES,
  type OrganizationInvitationExpiryMode,
  type OrganizationInvitationStatus,
  type OrganizationInvitationUsageMode,
} from '../lib/invitation'
import type {
  OrganizationInvitation,
  OrganizationInvitationPayload,
} from '../types'

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    createOrganizationInvitation: vi.fn(),
    getOrganizationInvitations: vi.fn(),
    revokeOrganizationInvitation: vi.fn(),
  }
})

function ok<T>(data: T) {
  return { success: true, message: '', data }
}

const nowSeconds = Math.floor(Date.now() / 1000)

function makeInvitation(
  overrides: Partial<OrganizationInvitation> &
    Pick<OrganizationInvitation, 'id' | 'token'>
): OrganizationInvitation {
  return {
    organization_id: 1,
    max_uses: 1,
    used_count: 0,
    expires_at: 0,
    revoked_at: 0,
    created_by: 1,
    created_at: nowSeconds,
    updated_at: nowSeconds,
    ...overrides,
  }
}

function renderDialog() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <OrganizationInvitationsDialog
        open
        onOpenChange={vi.fn()}
        organization={{ id: 1, name: 'acme', display_name: 'Acme Corp' }}
      />
    </QueryClientProvider>
  )
}

describe('organization invitation rules', () => {
  type PayloadCase = {
    name: string
    usageMode: OrganizationInvitationUsageMode
    maxUses: number
    expiryMode: OrganizationInvitationExpiryMode
    expiryValue: number
    expected: OrganizationInvitationPayload | null
  }

  const payloadCases: PayloadCase[] = [
    {
      name: 'one-time permanent',
      usageMode: 'one_time',
      maxUses: 10,
      expiryMode: 'permanent',
      expiryValue: 7,
      expected: { max_uses: 1, expires_in_minutes: 0 },
    },
    {
      name: 'one-time 7 days',
      usageMode: 'one_time',
      maxUses: 3,
      expiryMode: 'days',
      expiryValue: 7,
      expected: { max_uses: 1, expires_in_minutes: 10080 },
    },
    {
      name: 'limited 25 users in 2 hours',
      usageMode: 'limited',
      maxUses: 25,
      expiryMode: 'hours',
      expiryValue: 2,
      expected: { max_uses: 25, expires_in_minutes: 120 },
    },
    {
      name: 'unlimited users in 30 minutes',
      usageMode: 'unlimited',
      maxUses: 9,
      expiryMode: 'minutes',
      expiryValue: 30,
      expected: { max_uses: 0, expires_in_minutes: 30 },
    },
    {
      name: 'maximum users and 10-year boundary',
      usageMode: 'limited',
      maxUses: MAX_ORGANIZATION_INVITATION_USES,
      expiryMode: 'days',
      expiryValue: 3650,
      expected: {
        max_uses: 100000,
        expires_in_minutes: MAX_ORGANIZATION_INVITATION_EXPIRY_MINUTES,
      },
    },
    {
      name: 'zero limited users',
      usageMode: 'limited',
      maxUses: 0,
      expiryMode: 'permanent',
      expiryValue: 1,
      expected: null,
    },
    {
      name: 'fractional limited users',
      usageMode: 'limited',
      maxUses: 1.5,
      expiryMode: 'permanent',
      expiryValue: 1,
      expected: null,
    },
    {
      name: 'limited users above the maximum',
      usageMode: 'limited',
      maxUses: MAX_ORGANIZATION_INVITATION_USES + 1,
      expiryMode: 'permanent',
      expiryValue: 1,
      expected: null,
    },
    {
      name: 'zero duration',
      usageMode: 'one_time',
      maxUses: 1,
      expiryMode: 'days',
      expiryValue: 0,
      expected: null,
    },
    {
      name: 'fractional duration',
      usageMode: 'one_time',
      maxUses: 1,
      expiryMode: 'hours',
      expiryValue: 1.5,
      expected: null,
    },
    {
      name: 'duration above 10 years in days',
      usageMode: 'one_time',
      maxUses: 1,
      expiryMode: 'days',
      expiryValue: 3651,
      expected: null,
    },
    {
      name: 'duration above 10 years in hours',
      usageMode: 'one_time',
      maxUses: 1,
      expiryMode: 'hours',
      expiryValue: 87601,
      expected: null,
    },
    {
      name: 'duration above 10 years in minutes',
      usageMode: 'one_time',
      maxUses: 1,
      expiryMode: 'minutes',
      expiryValue: MAX_ORGANIZATION_INVITATION_EXPIRY_MINUTES + 1,
      expected: null,
    },
  ]

  it.each(payloadCases)(
    'builds the backend payload for $name',
    ({ usageMode, maxUses, expiryMode, expiryValue, expected }) => {
      expect(
        buildOrganizationInvitationPayload({
          usageMode,
          maxUses,
          expiryMode,
          expiryValue,
        })
      ).toEqual(expected)
    }
  )

  it('limits expiry duration inputs to the 10-year maximum in each unit', () => {
    expect(getInvitationExpiryMaxValue('minutes')).toBe(
      MAX_ORGANIZATION_INVITATION_EXPIRY_MINUTES
    )
    expect(getInvitationExpiryMaxValue('hours')).toBe(87600)
    expect(getInvitationExpiryMaxValue('days')).toBe(3650)
    expect(getInvitationExpiryMaxValue('permanent')).toBe(0)
  })

  it.each([
    {
      name: 'a permanent unlimited link',
      invitation: {
        revoked_at: 0,
        expires_at: 0,
        max_uses: 0,
        used_count: 12,
      },
      now: 100,
      expected: 'active',
    },
    {
      name: 'a link before its expiry second',
      invitation: {
        revoked_at: 0,
        expires_at: 101,
        max_uses: 0,
        used_count: 0,
      },
      now: 100,
      expected: 'active',
    },
    {
      name: 'a link at its expiry second',
      invitation: {
        revoked_at: 0,
        expires_at: 100,
        max_uses: 0,
        used_count: 0,
      },
      now: 100,
      expected: 'expired',
    },
    {
      name: 'a link whose usage reached the limit',
      invitation: {
        revoked_at: 0,
        expires_at: 0,
        max_uses: 2,
        used_count: 2,
      },
      now: 100,
      expected: 'exhausted',
    },
    {
      name: 'a revoked link even when expired and exhausted',
      invitation: {
        revoked_at: 1,
        expires_at: 50,
        max_uses: 1,
        used_count: 1,
      },
      now: 100,
      expected: 'revoked',
    },
  ] as {
    name: string
    invitation: Pick<
      OrganizationInvitation,
      'revoked_at' | 'expires_at' | 'max_uses' | 'used_count'
    >
    now: number
    expected: OrganizationInvitationStatus
  }[])('classifies $name as $expected', ({ invitation, now, expected }) => {
    expect(getOrganizationInvitationStatus(invitation, now)).toBe(expected)
  })

  it('builds a sign-up link on the current origin with an encoded invite token', () => {
    expect(getOrganizationInvitationLink('a b/c')).toBe(
      `${window.location.origin}/sign-up?invite=a%20b%2Fc`
    )
  })
})

describe('OrganizationInvitationsDialog', () => {
  beforeEach(() => {
    vi.mocked(createOrganizationInvitation).mockReset()
    vi.mocked(getOrganizationInvitations).mockReset()
    vi.mocked(revokeOrganizationInvitation).mockReset()
  })

  it('renders invitation usage states and only offers copy and invalidate for active links', async () => {
    vi.mocked(getOrganizationInvitations).mockResolvedValue(
      ok([
        makeInvitation({
          id: 11,
          token: 'active-limited',
          max_uses: 5,
          used_count: 2,
          expires_at: nowSeconds + 3600,
        }),
        makeInvitation({
          id: 12,
          token: 'active-unlimited',
          max_uses: 0,
          used_count: 1,
        }),
        makeInvitation({
          id: 13,
          token: 'revoked-token',
          revoked_at: nowSeconds - 10,
        }),
        makeInvitation({
          id: 14,
          token: 'expired-token',
          expires_at: nowSeconds - 10,
        }),
        makeInvitation({
          id: 15,
          token: 'exhausted-token',
          max_uses: 2,
          used_count: 2,
        }),
      ])
    )
    renderDialog()

    const dialog = await screen.findByRole('dialog')
    const activeLink = `${window.location.origin}/sign-up?invite=active-limited`
    expect(await within(dialog).findByText(activeLink)).toBeVisible()
    expect(within(dialog).getByText('Invite links')).toBeVisible()
    expect(
      within(dialog).getByText(
        'Create registration links for Acme Corp. New users who sign up through a link join this organization automatically.'
      )
    ).toBeVisible()
    expect(within(dialog).getByText('5 invitation links')).toBeVisible()
    expect(within(dialog).getByText('2 / 5')).toBeVisible()
    expect(within(dialog).getByText('1 / Unlimited')).toBeVisible()
    expect(within(dialog).getAllByText('Active')).toHaveLength(2)
    expect(within(dialog).getByText('Invalidated')).toBeVisible()
    expect(within(dialog).getByText('Expired')).toBeVisible()
    expect(within(dialog).getByText('Exhausted')).toBeVisible()
    expect(
      within(dialog).getAllByRole('button', { name: 'Copy invitation link' })
    ).toHaveLength(2)
    expect(
      within(dialog).getAllByRole('button', { name: 'Invalidate' })
    ).toHaveLength(2)
    expect(within(dialog).getByText(activeLink)).not.toHaveClass('line-through')
    expect(
      within(dialog).getByText(
        `${window.location.origin}/sign-up?invite=revoked-token`
      )
    ).toHaveClass('line-through')
  })

  it('confirms before invalidating an active invitation link', async () => {
    const active = makeInvitation({
      id: 11,
      token: 'active-limited',
      max_uses: 5,
      used_count: 2,
      expires_at: nowSeconds + 3600,
    })
    vi.mocked(getOrganizationInvitations).mockResolvedValue(ok([active]))
    vi.mocked(revokeOrganizationInvitation).mockResolvedValue(
      ok({ ...active, revoked_at: nowSeconds })
    )
    const user = userEvent.setup()
    renderDialog()

    const dialog = await screen.findByRole('dialog')
    await user.click(
      await within(dialog).findByRole('button', { name: 'Invalidate' })
    )

    const confirm = await screen.findByRole('alertdialog')
    expect(
      within(confirm).getByText('Invalidate invitation link')
    ).toBeVisible()
    expect(
      within(confirm).getByText(
        'Invalidate this invitation link? New users will no longer be able to join through it.'
      )
    ).toBeVisible()
    expect(revokeOrganizationInvitation).not.toHaveBeenCalled()

    await user.click(
      within(confirm).getByRole('button', { name: 'Invalidate' })
    )
    await waitFor(() =>
      expect(revokeOrganizationInvitation).toHaveBeenCalledWith(1, 11)
    )
  })

  it('creates a one-time link by default and submits the configured rule', async () => {
    vi.mocked(getOrganizationInvitations).mockResolvedValue(ok([]))
    vi.mocked(createOrganizationInvitation).mockResolvedValue(
      ok(makeInvitation({ id: 21, token: 'new-token' }))
    )
    const user = userEvent.setup()
    renderDialog()

    const dialog = await screen.findByRole('dialog')
    expect(
      await within(dialog).findByText('No invitation links yet')
    ).toBeVisible()
    expect(within(dialog).getByText('0 invitation links')).toBeVisible()
    expect(
      within(dialog).queryByLabelText('Maximum users')
    ).not.toBeInTheDocument()
    expect(within(dialog).getByLabelText('Duration')).toHaveValue(7)

    await user.click(
      within(dialog).getByRole('button', { name: 'Create link' })
    )
    await waitFor(() =>
      expect(createOrganizationInvitation).toHaveBeenCalledWith(1, {
        max_uses: 1,
        expires_in_minutes: 10080,
      })
    )
  })

  it('updates the create payload for limited, unlimited and permanent rules', async () => {
    vi.mocked(getOrganizationInvitations).mockResolvedValue(ok([]))
    vi.mocked(createOrganizationInvitation).mockResolvedValue(
      ok(makeInvitation({ id: 22, token: 'created-token' }))
    )
    const user = userEvent.setup()
    renderDialog()

    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText('No invitation links yet')
    await user.selectOptions(
      within(dialog).getByLabelText('Usage mode'),
      'limited'
    )
    const maxUses = within(dialog).getByLabelText('Maximum users')
    await user.clear(maxUses)
    await user.type(maxUses, '25')
    await user.selectOptions(
      within(dialog).getByLabelText('Validity period'),
      'hours'
    )
    const duration = within(dialog).getByLabelText('Duration')
    await user.clear(duration)
    await user.type(duration, '2')

    await user.click(
      within(dialog).getByRole('button', { name: 'Create link' })
    )
    await waitFor(() =>
      expect(createOrganizationInvitation).toHaveBeenCalledWith(1, {
        max_uses: 25,
        expires_in_minutes: 120,
      })
    )
    await waitFor(() =>
      expect(
        within(dialog).getByRole('button', { name: 'Create link' })
      ).toBeEnabled()
    )

    vi.mocked(createOrganizationInvitation).mockClear()
    await user.selectOptions(
      within(dialog).getByLabelText('Usage mode'),
      'unlimited'
    )
    expect(
      within(dialog).queryByLabelText('Maximum users')
    ).not.toBeInTheDocument()
    await user.selectOptions(
      within(dialog).getByLabelText('Validity period'),
      'permanent'
    )
    expect(within(dialog).queryByLabelText('Duration')).not.toBeInTheDocument()
    await user.click(
      within(dialog).getByRole('button', { name: 'Create link' })
    )
    await waitFor(() =>
      expect(createOrganizationInvitation).toHaveBeenCalledWith(1, {
        max_uses: 0,
        expires_in_minutes: 0,
      })
    )
  })

  it('keeps the duration input before the unit select in one validity period group', async () => {
    vi.mocked(getOrganizationInvitations).mockResolvedValue(ok([]))
    const user = userEvent.setup()
    renderDialog()

    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText('No invitation links yet')
    const duration = within(dialog).getByLabelText('Duration')
    const unitSelect = within(dialog).getByLabelText('Validity period')
    const group = duration.closest<HTMLElement>('[role="group"]')

    expect(group).toContainElement(unitSelect)
    expect(
      duration.compareDocumentPosition(unitSelect) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    expect(
      within(unitSelect).getByRole('option', { name: 'Permanent' })
    ).toBeInTheDocument()
    expect(duration).toHaveAttribute('max', '3650')

    await user.selectOptions(unitSelect, 'hours')
    expect(within(dialog).getByLabelText('Duration')).toHaveAttribute(
      'max',
      '87600'
    )

    await user.selectOptions(unitSelect, 'permanent')
    expect(within(dialog).queryByLabelText('Duration')).not.toBeInTheDocument()
    expect(group).toContainElement(unitSelect)
  })

  it('disables link creation and explains invalid numeric settings', async () => {
    vi.mocked(getOrganizationInvitations).mockResolvedValue(ok([]))
    const user = userEvent.setup()
    renderDialog()

    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText('No invitation links yet')
    await user.selectOptions(
      within(dialog).getByLabelText('Usage mode'),
      'limited'
    )
    const maxUses = within(dialog).getByLabelText('Maximum users')
    await user.clear(maxUses)
    await user.type(maxUses, '0')

    expect(
      await within(dialog).findByText(
        'Enter a positive whole number within the allowed range.'
      )
    ).toBeVisible()
    expect(
      within(dialog).getByRole('button', { name: 'Create link' })
    ).toBeDisabled()
    expect(createOrganizationInvitation).not.toHaveBeenCalled()
  })

  it('shows the load failure message when invitation links cannot be loaded', async () => {
    vi.mocked(getOrganizationInvitations).mockResolvedValue({
      success: false,
      message: 'Failed to load invitation links',
    })
    renderDialog()

    expect(
      await screen.findByText('Failed to load invitation links')
    ).toBeVisible()
  })
})

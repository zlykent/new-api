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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useForm, useWatch } from 'react-hook-form'
import { describe, expect, test, vi } from 'vitest'

import { Form } from '@/components/ui/form'

import { TenantModelsField } from '../components/tenant-models-field'
import {
  TENANT_POLICY_DEFAULT_VALUES,
  type TenantPolicyFormValues,
} from '../lib'

vi.mock('@/lib/lobe-icon', () => ({
  getLobeIcon: () => null,
}))

function TenantModelsHarness(props: {
  models: string[]
  initialModels?: string[]
  disabled?: boolean
}) {
  const form = useForm<TenantPolicyFormValues>({
    defaultValues: {
      ...TENANT_POLICY_DEFAULT_VALUES,
      models: props.initialModels ?? [],
    },
  })
  const models = useWatch({ control: form.control, name: 'models' })
  return (
    <Form {...form}>
      <TenantModelsField models={props.models} disabled={props.disabled} />
      <output data-testid='form-models'>{JSON.stringify(models ?? [])}</output>
    </Form>
  )
}

function currentModels(): string[] {
  return JSON.parse(screen.getByTestId('form-models').textContent ?? '[]')
}

async function openSyncDialog() {
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Sync models' }))
  const dialog = await screen.findByRole('dialog', { name: 'Sync models' })
  return { user, dialog }
}

describe('TenantModelsField', () => {
  test('shows the All models hint when no models are selected', () => {
    render(<TenantModelsHarness models={['gpt-4o']} />)

    expect(screen.getByText('All models')).toBeVisible()
    expect(screen.queryByRole('list')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sync models' })).toBeEnabled()
  })

  test('removes a model from the inline list when its remove button is clicked', async () => {
    const user = userEvent.setup()
    render(
      <TenantModelsHarness
        models={['gpt-4o', 'deepseek-chat']}
        initialModels={['gpt-4o', 'deepseek-chat']}
      />
    )

    const list = screen.getByRole('list')
    expect(within(list).getByText('gpt-4o')).toBeVisible()
    expect(within(list).getByText('deepseek-chat')).toBeVisible()

    await user.click(screen.getByRole('button', { name: 'Remove gpt-4o' }))

    expect(currentModels()).toEqual(['deepseek-chat'])
    expect(
      screen.queryByRole('button', { name: 'Remove gpt-4o' })
    ).not.toBeInTheDocument()

    await user.click(
      screen.getByRole('button', { name: 'Remove deepseek-chat' })
    )

    expect(currentModels()).toEqual([])
    expect(screen.getByText('All models')).toBeVisible()
  })

  test('shows selected and unselected models grouped by provider in the sync dialog', async () => {
    render(
      <TenantModelsHarness
        models={['deepseek-chat', 'gpt-4o']}
        initialModels={['deepseek-chat']}
      />
    )
    const { user, dialog } = await openSyncDialog()

    expect(within(dialog).getByText('1 selected models')).toBeVisible()
    const deepseekGroup = within(dialog).getByRole('region', {
      name: 'DeepSeek',
    })
    const openaiGroup = within(dialog).getByRole('region', { name: 'OpenAI' })
    expect(
      within(deepseekGroup).getByRole('button', { name: 'deepseek-chat' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(deepseekGroup).getByRole('button', {
        name: 'Remove deepseek-chat',
      })
    ).toBeVisible()
    expect(
      within(openaiGroup).getByRole('button', { name: 'gpt-4o' })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(
      within(openaiGroup).queryByRole('button', { name: 'Remove gpt-4o' })
    ).not.toBeInTheDocument()

    await user.click(
      within(openaiGroup).getByRole('button', { name: 'gpt-4o' })
    )
    expect(
      within(openaiGroup).getByRole('button', { name: 'gpt-4o' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(within(dialog).getByText('2 selected models')).toBeVisible()

    await user.click(within(dialog).getByRole('button', { name: 'Apply' }))

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(currentModels()).toEqual(['deepseek-chat', 'gpt-4o'])
    const list = screen.getByRole('list')
    expect(within(list).getByText('gpt-4o')).toBeVisible()
  })

  test('indents model rows beneath provider headers and places action icons on the trailing side', async () => {
    render(
      <TenantModelsHarness
        models={['deepseek-chat', 'gpt-4o']}
        initialModels={['deepseek-chat']}
      />
    )
    const { dialog } = await openSyncDialog()
    const deepseekGroup = within(dialog).getByRole('region', {
      name: 'DeepSeek',
    })
    const modelList = within(deepseekGroup).getByRole('list')
    expect(modelList).toHaveClass('ml-3', 'border-l', 'pl-2')

    const selectedToggle = within(deepseekGroup).getByRole('button', {
      name: 'deepseek-chat',
    })
    const selectedName = within(selectedToggle).getByText('deepseek-chat')
    const selectedIcon = selectedToggle.lastElementChild
    expect(selectedIcon).toHaveAttribute('aria-hidden', 'true')
    expect(
      selectedName.compareDocumentPosition(selectedIcon as Node) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    const removeButton = within(deepseekGroup).getByRole('button', {
      name: 'Remove deepseek-chat',
    })
    expect(
      selectedToggle.compareDocumentPosition(removeButton) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()

    const openaiGroup = within(dialog).getByRole('region', { name: 'OpenAI' })
    const unselectedToggle = within(openaiGroup).getByRole('button', {
      name: 'gpt-4o',
    })
    const unselectedName = within(unselectedToggle).getByText('gpt-4o')
    const unselectedIcon = unselectedToggle.lastElementChild
    expect(unselectedIcon).toHaveAttribute('aria-hidden', 'true')
    expect(
      unselectedName.compareDocumentPosition(unselectedIcon as Node) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
  })

  test('shows the category count on the left and batch select/remove controls on the trailing side', async () => {
    render(
      <TenantModelsHarness
        models={['deepseek-chat', 'deepseek-reasoner', 'gpt-4o']}
        initialModels={['deepseek-chat']}
      />
    )
    const { user, dialog } = await openSyncDialog()
    const deepseekGroup = within(dialog).getByRole('region', {
      name: 'DeepSeek',
    })
    const label = within(deepseekGroup).getByText('DeepSeek')
    const count = within(deepseekGroup).getByText('2')
    const batchButton = within(deepseekGroup).getByRole('button', {
      name: 'Select all models in DeepSeek',
    })

    expect(
      label.compareDocumentPosition(count) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    expect(
      count.compareDocumentPosition(batchButton) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()

    await user.click(batchButton)

    expect(
      within(deepseekGroup).getByRole('button', { name: 'deepseek-chat' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(deepseekGroup).getByRole('button', {
        name: 'deepseek-reasoner',
      })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(within(dialog).getByText('2 selected models')).toBeVisible()

    const removeBatch = within(deepseekGroup).getByRole('button', {
      name: 'Remove all models in DeepSeek',
    })
    await user.click(removeBatch)

    expect(
      within(deepseekGroup).getByRole('button', { name: 'deepseek-chat' })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(
      within(deepseekGroup).getByRole('button', {
        name: 'deepseek-reasoner',
      })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(within(dialog).getByText('0 selected models')).toBeVisible()
    expect(
      within(deepseekGroup).getByRole('button', {
        name: 'Select all models in DeepSeek',
      })
    ).toBeVisible()
  })

  test('collapses and expands a provider category without changing the selection', async () => {
    render(
      <TenantModelsHarness
        models={['deepseek-chat', 'deepseek-reasoner', 'gpt-4o']}
        initialModels={['deepseek-chat']}
      />
    )
    const { user, dialog } = await openSyncDialog()
    const deepseekGroup = within(dialog).getByRole('region', {
      name: 'DeepSeek',
    })
    const header = within(deepseekGroup).getByRole('button', {
      name: 'Collapse DeepSeek',
    })
    expect(header).toHaveAttribute('aria-expanded', 'true')

    await user.click(header)

    const collapsedHeader = within(deepseekGroup).getByRole('button', {
      name: 'Expand DeepSeek',
    })
    expect(collapsedHeader).toHaveAttribute('aria-expanded', 'false')
    expect(
      within(deepseekGroup).queryByRole('button', { name: 'deepseek-chat' })
    ).not.toBeInTheDocument()
    expect(
      within(deepseekGroup).getByRole('button', {
        name: 'Select all models in DeepSeek',
      })
    ).toBeVisible()

    collapsedHeader.focus()
    await user.keyboard('{Enter}')

    expect(
      within(deepseekGroup).getByRole('button', { name: 'Collapse DeepSeek' })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(deepseekGroup).getByRole('button', { name: 'deepseek-chat' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(within(dialog).getByText('1 selected models')).toBeVisible()
  })

  test('expands collapsed categories when the search query changes', async () => {
    render(<TenantModelsHarness models={['deepseek-chat', 'gpt-4o']} />)
    const { user, dialog } = await openSyncDialog()
    const deepseekGroup = within(dialog).getByRole('region', {
      name: 'DeepSeek',
    })

    await user.click(
      within(deepseekGroup).getByRole('button', { name: 'Collapse DeepSeek' })
    )
    expect(
      within(deepseekGroup).queryByRole('button', { name: 'deepseek-chat' })
    ).not.toBeInTheDocument()

    await user.type(
      within(dialog).getByRole('textbox', { name: 'Search models...' }),
      'deep'
    )

    expect(
      within(deepseekGroup).getByRole('button', { name: 'Collapse DeepSeek' })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(deepseekGroup).getByRole('button', { name: 'deepseek-chat' })
    ).toBeVisible()
  })

  test('removes a selected model inside the sync dialog before applying', async () => {
    render(
      <TenantModelsHarness
        models={['deepseek-chat', 'gpt-4o']}
        initialModels={['deepseek-chat', 'gpt-4o']}
      />
    )
    const { user, dialog } = await openSyncDialog()

    await user.click(
      within(dialog).getByRole('button', { name: 'Remove deepseek-chat' })
    )

    expect(
      within(dialog).getByRole('button', { name: 'deepseek-chat' })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(
      within(dialog).queryByRole('button', { name: 'Remove deepseek-chat' })
    ).not.toBeInTheDocument()
    expect(within(dialog).getByText('1 selected models')).toBeVisible()

    await user.click(within(dialog).getByRole('button', { name: 'Apply' }))

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(currentModels()).toEqual(['gpt-4o'])
  })

  test('clears every draft selection with Remove all models', async () => {
    render(
      <TenantModelsHarness
        models={['deepseek-chat', 'gpt-4o']}
        initialModels={['deepseek-chat', 'gpt-4o']}
      />
    )
    const { user, dialog } = await openSyncDialog()
    const removeAll = within(dialog).getByRole('button', {
      name: 'Remove all models',
    })
    expect(removeAll).toBeEnabled()

    await user.click(removeAll)

    expect(removeAll).toBeDisabled()
    expect(within(dialog).getByText('0 selected models')).toBeVisible()
    expect(
      within(dialog).getByRole('button', { name: 'deepseek-chat' })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(
      within(dialog).getByRole('button', { name: 'gpt-4o' })
    ).toHaveAttribute('aria-pressed', 'false')

    await user.click(within(dialog).getByRole('button', { name: 'Apply' }))

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(currentModels()).toEqual([])
    expect(screen.getByText('All models')).toBeVisible()
  })

  test('filters models by search and adds a custom model with Enter', async () => {
    render(<TenantModelsHarness models={['deepseek-chat', 'gpt-4o']} />)
    const { user, dialog } = await openSyncDialog()
    const search = within(dialog).getByRole('textbox', {
      name: 'Search models...',
    })

    await user.type(search, 'zzz')
    expect(within(dialog).getByText('No matching items')).toBeVisible()
    expect(
      within(dialog).getByRole('button', { name: 'Add "zzz"' })
    ).toBeVisible()

    await user.clear(search)
    await user.type(search, 'deep')
    expect(
      within(dialog).getByRole('button', { name: 'deepseek-chat' })
    ).toBeVisible()
    expect(
      within(dialog).queryByRole('button', { name: 'gpt-4o' })
    ).not.toBeInTheDocument()
    expect(
      within(dialog).getByRole('button', { name: 'Add "deep"' })
    ).toBeVisible()

    await user.clear(search)
    await user.type(search, 'my-custom-model{Enter}')

    expect(search).toHaveValue('')
    expect(
      within(dialog).getByRole('button', { name: 'my-custom-model' })
    ).toHaveAttribute('aria-pressed', 'true')
    await user.click(within(dialog).getByRole('button', { name: 'Apply' }))

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(currentModels()).toEqual(['my-custom-model'])
  })

  test('discards unconfirmed dialog changes when cancelled', async () => {
    render(
      <TenantModelsHarness
        models={['deepseek-chat', 'gpt-4o']}
        initialModels={['deepseek-chat']}
      />
    )
    const first = await openSyncDialog()

    await first.user.click(
      within(first.dialog).getByRole('button', { name: 'gpt-4o' })
    )
    await first.user.click(
      within(first.dialog).getByRole('button', { name: 'Cancel' })
    )

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(currentModels()).toEqual(['deepseek-chat'])

    const second = await openSyncDialog()
    expect(
      within(second.dialog).getByRole('button', { name: 'deepseek-chat' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(second.dialog).getByRole('button', { name: 'gpt-4o' })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(within(second.dialog).getByText('1 selected models')).toBeVisible()
  })

  test('keeps selected models that are not in the available model list', async () => {
    render(
      <TenantModelsHarness
        models={['gpt-4o']}
        initialModels={['legacy-model']}
      />
    )
    expect(
      within(screen.getByRole('list')).getByText('legacy-model')
    ).toBeVisible()

    const { user, dialog } = await openSyncDialog()
    const otherGroup = within(dialog).getByRole('region', { name: 'Other' })
    expect(
      within(otherGroup).getByRole('button', { name: 'legacy-model' })
    ).toHaveAttribute('aria-pressed', 'true')

    await user.click(within(dialog).getByRole('button', { name: 'gpt-4o' }))
    await user.click(within(dialog).getByRole('button', { name: 'Apply' }))

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(currentModels()).toEqual(['legacy-model', 'gpt-4o'])
    const list = screen.getByRole('list')
    expect(within(list).getByText('legacy-model')).toBeVisible()
    expect(within(list).getByText('gpt-4o')).toBeVisible()
  })

  test('disables the sync button and inline remove actions when disabled', () => {
    render(
      <TenantModelsHarness
        models={['gpt-4o']}
        initialModels={['gpt-4o']}
        disabled
      />
    )

    expect(screen.getByRole('button', { name: 'Sync models' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Remove gpt-4o' })).toBeDisabled()
  })
})

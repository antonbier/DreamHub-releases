<!--
  The boxes DreamHub controls (docs/MULTIDEVICE_PLAN.md, M3) — admin only.
  The first box is the one DreamHub was set up with; its address and login
  stay under Services → WebControl. Further boxes are added by address and
  the login of their web interface; "Test" tries it before anything is
  saved. Removing a box is previewed first, like every change.
-->
<template>
  <section class="rounded-sm border border-line bg-tile p-5">
    <h2 data-fold-title class="mb-1 text-[15.5px] font-semibold">{{ t('boxes.manage.title') }}</h2>
    <p class="mb-4 text-[13px] text-muted">{{ t('boxes.manage.subtitle') }}</p>

    <ul class="mb-4 flex flex-col">
      <li v-for="b in boxes" :key="b.id" class="border-b border-line-soft py-2.5 last:border-none">
        <div class="flex items-center gap-3">
          <span class="h-3 w-3 shrink-0 rounded-full" :style="{ background: `var(--dh-profile-${b.color || 'slate'})` }" aria-hidden="true" />
          <span class="min-w-0 flex-1">
            <span class="block truncate text-[14px] font-semibold text-text">{{ b.name }}</span>
            <span class="block truncate text-[12.5px] text-faint">
              {{ b.full ? t('boxes.manage.thisMachine') : b.url }}
              <template v-if="b.paired"> · {{ t('boxes.manage.paired') }}</template>
              <template v-if="!b.online"> · {{ t('boxes.selector.offline') }}</template>
            </span>
            <label v-if="libBox(b.id)" class="mt-1 flex flex-wrap items-center gap-x-2 text-[12.5px] text-muted" :title="libBox(b.id)?.selected ? t('boxes.manage.inLibraryLocked') : t('boxes.manage.inLibraryHint')">
              <input
                type="checkbox"
                :checked="libBox(b.id)?.shown"
                :disabled="libBox(b.id)?.selected || switching === b.id"
                data-testid="box-in-library"
                @change="toggleShown(b.id, ($event.target as HTMLInputElement).checked)"
              />
              <span>{{ t('boxes.manage.inLibrary') }}</span>
              <span v-if="libBox(b.id)?.selected" class="basis-full ps-5 text-faint">{{ t('boxes.manage.inLibraryLocked') }}</span>
              <span v-else-if="libBox(b.id)?.shown && !libBox(b.id)?.online && !libBox(b.id)?.syncedAt" class="basis-full ps-5 text-faint" data-testid="box-never-read">{{ t('boxes.manage.inLibraryNever') }}</span>
              <span v-else-if="libBox(b.id)?.capped" class="basis-full ps-5 text-warn" data-testid="box-capped">{{ t('boxes.manage.inLibraryCapped') }}</span>
            </label>
            <button v-if="offerPairing(b)" type="button" class="mt-0.5 block text-start text-[12.5px] text-accent hover:underline" @click="edit(b.id)">
              {{ t('boxes.manage.dreamhubFound', { version: detected[b.id]?.version ?? '' }) }}
            </button>
          </span>
          <button type="button" class="shrink-0 text-[13px] text-accent hover:underline" :aria-expanded="editing === b.id" @click="edit(b.id)">
            {{ t('boxes.manage.edit') }}
          </button>
        </div>
        <template v-if="editing === b.id">
          <BoxForm
            class="mt-3"
            :box="b"
            :busy="busy"
            :error="error"
            @save="(input) => save(b.id, input)"
            @remove="startRemove(b)"
            @cancel="editing = ''"
          />
          <BoxPairing v-if="!b.full" class="mt-3" :box="b" :detected="detected[b.id]" :container-first="container && b.id === 'main'" @changed="load" />
          <PlanPreview
            v-if="removal && removal.id === b.id"
            class="mt-3"
            :plan="removal.plan"
            :confirm-label="t('boxes.manage.removeConfirm')"
            :busy="busy"
            :error="error"
            danger
            @confirm="applyRemoval"
            @cancel="removal = null"
          >
            {{ t('boxes.manage.removeText', { name: b.name }) }}
          </PlanPreview>
        </template>
      </li>
    </ul>

    <BoxForm v-if="adding" :busy="busy" :error="error" @save="(input) => save(null, input)" @cancel="adding = false" />
    <button v-else type="button" class="btn-primary" @click="add">
      {{ t('boxes.manage.add') }}
    </button>
    <p v-if="!adding" class="mt-2 text-[12.5px] text-faint">{{ t('boxes.manage.basicHint') }}</p>
    <PairThisBox />
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import BoxForm from './BoxForm.vue'
import BoxPairing from './BoxPairing.vue'
import PairThisBox from './PairThisBox.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import { api } from '@/api/client'
import { useBoxesStore } from '@/stores/boxes'
import { useAuth } from '@/composables/useAuth'
import { useLibraryBoxes } from '@/composables/useLibraryBoxes'
import { boxErrorKey } from './boxErrors'
import type { BoxDetected, BoxInfo, BoxInput, Plan } from '@/api/types'

const props = defineProps<{ editFirst?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const store = useBoxesStore()
const { container } = useAuth()
const boxes = ref<BoxInfo[]>([])
// The switch *Show in the library* (X-D2): the household's, one per box; the selected box is always on.
const { boxes: libBoxes, load: loadLibBoxes } = useLibraryBoxes()
const libBox = (id: string) => libBoxes.value.find((x) => x.id === id)
const switching = ref('')
async function toggleShown(id: string, show: boolean) {
  switching.value = id
  try {
    await api.library.boxShow(id, show)
  } catch {
    // The box list below shows what is stored; nothing changed.
  } finally {
    await loadLibBoxes()
    switching.value = ''
  }
}
const editing = ref('')
const adding = ref(false)
const busy = ref(false)
const error = ref('')
const removal = ref<{ id: string; plan: Plan } | null>(null)
// Where a DreamHub answers next to a box (asked without a login), by box id;
// a box missing here has not been asked yet.
const detected = ref<Record<string, BoxDetected>>({})

// A DreamHub answers there and the two are not connected yet: offer it.
const offerPairing = (b: BoxInfo) => !b.paired && !!detected.value[b.id]?.found

async function detect(list: BoxInfo[]) {
  await Promise.all(
    list
      .filter((b) => !b.full && !b.paired && b.url)
      .map(async (b) => {
        try {
          detected.value = { ...detected.value, [b.id]: await api.boxes.detect({ url: b.url }) }
        } catch {
          // Not knowing is fine: the box just gets no offer.
        }
      }),
  )
}

async function load() {
  const res = await api.boxes.list()
  boxes.value = res.boxes
  void detect(res.boxes)
  void loadLibBoxes()
  // The selector and the rest of the app follow the change.
  await store.refresh()
  // The setup assistant asks for the first box's address (container image).
  if (props.editFirst && !openedFirst && boxes.value.length > 0) {
    openedFirst = true
    editing.value = boxes.value[0].id
  }
}
let openedFirst = false
watch(
  () => props.editFirst,
  (v) => {
    if (v && !openedFirst && boxes.value.length > 0) {
      openedFirst = true
      editing.value = boxes.value[0].id
    }
  },
)
const route = useRoute()
onMounted(() => {
  void load().catch(() => {})
  // "Add another box" in General lands here with the form open.
  if (route.query.add === '1') adding.value = true
})

function edit(id: string) {
  adding.value = false
  error.value = ''
  removal.value = null
  editing.value = editing.value === id ? '' : id
}

function add() {
  editing.value = ''
  error.value = ''
  adding.value = true
}

async function save(id: string | null, input: BoxInput) {
  busy.value = true
  error.value = ''
  try {
    let created: BoxInfo | null = null
    if (id === null) created = await api.boxes.add(input)
    else await api.boxes.update(id, input)
    editing.value = ''
    adding.value = false
    await load()
    // A new box with a DreamHub on it: go straight to connecting the two.
    if (created?.url) {
      const found = await api.boxes.detect({ url: created.url }).catch(() => null)
      if (found?.found) editing.value = created.id
    }
    emit('changed')
  } catch (err) {
    error.value = t(boxErrorKey(err))
  } finally {
    busy.value = false
  }
}

async function startRemove(b: BoxInfo) {
  busy.value = true
  error.value = ''
  try {
    removal.value = { id: b.id, plan: (await api.boxes.planRemove(b.id)).plan }
  } catch (err) {
    error.value = t(boxErrorKey(err))
  } finally {
    busy.value = false
  }
}

async function applyRemoval() {
  if (!removal.value) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(removal.value.plan.id)
    removal.value = null
    editing.value = ''
    await load()
  } catch (err) {
    error.value = t(boxErrorKey(err))
  } finally {
    busy.value = false
  }
}
</script>

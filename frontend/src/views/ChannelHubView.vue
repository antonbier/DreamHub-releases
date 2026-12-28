<!--
  ChannelHub (/channels, docs/archive/CHANNELHUB_PLAN.md): the box's channel list
  on a phone. Tabs, each its own address (?tab=): the bouquets and
  what's in them, finding channels (search, new since DreamHub's first
  look, in no bouquet, TV/radio, HD, provider), the channel check and the
  picon sets. Internet channels moved to /iptv (docs/archive/IPTV_PLAN.md). Editing goes
  through the BouquetEditor plugin; without the plugin, the hub says so.
-->
<template>
  <div class="mx-auto flex min-h-full max-w-content flex-col p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="list" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">
        {{ hubTitle("channels", "hub.channels") }}
      </h1>
    </div>
    <p class="mt-1 text-[13.5px] text-muted">{{ t("channels.intro") }}</p>

    <TabBar
      class="mt-4"
      :model-value="tab"
      :items="tabItems"
      :aria-label="t('channels.tabs.label')"
    />

    <!-- Bouquets -->
    <section v-if="tab === 'bouquets'" class="mt-4 flex flex-1 flex-col">
      <p v-if="bouquetsLoading" class="text-[14px] text-muted">
        {{ t("common.loading") }}
      </p>
      <p v-else-if="bouquetsFailed" class="text-[14px] text-muted">
        <ErrorText />
      </p>
      <template v-else>
        <p
          v-if="!editor"
          class="mb-3 rounded-sm border border-line bg-tile px-4 py-3 text-[13.5px] text-muted"
        >
          {{ t("channels.noEditor") }}
        </p>
        <p
          v-if="saved"
          class="mb-3 rounded-sm border border-ok bg-tile px-4 py-3 text-[13.5px] text-text"
          role="status"
        >
          {{ saved }}
        </p>
        <p v-if="editing && currentBouquet" class="hidden text-[15px] font-semibold text-text below-md:block" data-test="editing-name">{{ currentBouquet.name }}</p>
        <!-- While editing on a phone the other bouquets are out of the way: the list needs the room. -->
        <div class="flex flex-wrap gap-2" :class="editing ? 'below-md:hidden' : ''">
          <button
            v-for="b in bouquets"
            :key="b.ref"
            type="button"
            class="rounded-sm border px-3 py-2 text-start text-[14px] disabled:opacity-50"
            :class="
              openRef === b.ref
                ? 'border-accent bg-tile-2 text-text'
                : 'border-line bg-tile text-muted hover:text-text'
            "
            :aria-pressed="openRef === b.ref"
            :disabled="editing"
            @click="openBouquet(b.ref)"
          >
            <span class="block font-semibold">{{ b.name }}</span>
            <span class="block text-[12.5px] text-faint"
              >{{ t(`channels.kind.${b.kind}`) }} ·
              {{ t("channels.count", { n: b.count }, b.count) }}</span
            >
            <span
              v-if="b.feeds?.length"
              class="block text-[12.5px] text-faint"
              data-test="bouquet-feeds"
              >{{
                t(
                  "channels.bouquet.inFeed",
                  { names: b.feeds.join(", ") },
                  b.feeds.length,
                )
              }}</span
            >
          </button>
          <button
            v-if="editor && !editing"
            type="button"
            class="rounded-sm border border-dashed border-line px-3 py-2 text-[14px] text-accent hover:bg-tile-2"
            :aria-expanded="bouquetForm?.action === 'create'"
            @click="startBouquetAction('create')"
          >
            {{ t("channels.bouquet.create") }}
          </button>
          <button
            v-if="editor && !editing"
            type="button"
            class="rounded-sm border border-dashed border-line px-3 py-2 text-[14px] text-accent hover:bg-tile-2"
            :aria-expanded="tool?.kind === 'import'"
            data-test="open-import"
            @click="openTool('import')"
          >
            {{ t("channels.transfer.import") }}
          </button>
        </div>

        <!-- Creating, renaming or deleting a bouquet: a name, then the preview. -->
        <div
          v-if="bouquetForm"
          class="mt-3 rounded-sm border border-line bg-tile p-3"
        >
          <PlanPreview
            v-if="bouquetForm.plan"
            :plan="bouquetForm.plan"
            :confirm-label="t(`channels.bouquet.confirm.${bouquetForm.action}`)"
            :danger="bouquetForm.action === 'delete'"
            :busy="bouquetForm.busy"
            :error="bouquetForm.error"
            @confirm="applyBouquetAction"
            @cancel="bouquetForm = null"
          >
            <p v-for="(c, n) in bouquetForm.plan.changes" :key="n">
              {{ describeChange(c) }}
            </p>
            <p class="mt-2 text-[12.5px] text-faint">
              {{ t("channels.edit.backupNote") }}
            </p>
          </PlanPreview>
          <form
            v-else
            class="flex flex-wrap items-end gap-2"
            @submit.prevent="reviewBouquetAction"
          >
            <label
              v-if="bouquetForm.action !== 'delete'"
              class="flex flex-col gap-0.5 text-[13px]"
            >
              <span class="text-faint">{{ t("channels.bouquet.name") }}</span>
              <input
                v-model="bouquetForm.name"
                type="text"
                maxlength="60"
                class="w-56 rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text"
              />
            </label>
            <label
              v-if="bouquetForm.action === 'create'"
              class="flex flex-col gap-0.5 text-[13px]"
            >
              <span class="text-faint">{{ t("channels.find.kind") }}</span>
              <select
                v-model="bouquetForm.kind"
                class="rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text"
              >
                <option value="tv">{{ t("channels.kind.tv") }}</option>
                <option value="radio">{{ t("channels.kind.radio") }}</option>
              </select>
            </label>
            <p
              v-if="bouquetForm.action === 'delete'"
              class="text-[13.5px] text-text"
            >
              {{
                t("channels.bouquet.deleteAsk", {
                  name: currentBouquet?.name ?? "",
                })
              }}
            </p>
            <button
              type="submit"
              class="btn-primary"
              :disabled="
                bouquetForm.busy ||
                (bouquetForm.action !== 'delete' && !bouquetForm.name.trim())
              "
            >
              {{ t("channels.edit.review") }}
            </button>
            <button
              type="button"
              class="rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2"
              @click="bouquetForm = null"
            >
              {{ t("plan.cancel") }}
            </button>
            <p
              v-if="bouquetForm.error"
              class="w-full text-[13px] text-warn"
              role="alert"
            >
              {{ bouquetForm.error }}
            </p>
          </form>
        </div>

        <!-- One main action; the rest folds under "More" so the page stays calm -->
        <div
          v-if="currentBouquet && editor && !editing && !bouquetForm"
          class="mt-4 flex flex-wrap items-center gap-2"
        >
          <button type="button" class="btn-secondary below-md:min-h-11" data-test="start-edit" @click="startEditing()">
            {{ t("channels.edit.start") }}
          </button>
          <DropdownMenu>
            <template #trigger>
              <button
                type="button"
                class="rounded-sm px-3 py-1.5 text-[13.5px] text-accent hover:bg-tile-2 below-md:min-h-11"
                data-test="more-actions"
              >
                {{ t("channels.actions.more") }} ▾
              </button>
            </template>
            <template #panel="{ close }">
              <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="bouquet-rename" @click="startBouquetAction('rename'); close()">
                {{ t("channels.bouquet.rename") }}
              </button>
              <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="bouquet-sort" @click="startEditing('sort'); close()">
                {{ t("channels.actions.sort") }}
              </button>
              <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="open-export" @click="openTool('export'); close()">
                {{ t("channels.transfer.export") }}
              </button>
              <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] text-onair hover:bg-tile-2" data-test="bouquet-delete" @click="startBouquetAction('delete'); close()">
                {{ t("channels.bouquet.delete") }}
              </button>
            </template>
          </DropdownMenu>
        </div>

        <BouquetTransferSheet
          v-if="
            tool &&
            (tool.kind === 'export' || tool.kind === 'import') &&
            !editing
          "
          :key="tool.kind + tool.id"
          :mode="tool.kind"
          :bouquet="currentBouquet"
          :bouquets="bouquets"
          @close="tool = null"
          @done="toolDone"
        />
        <VavooProxyLine v-if="!editing" warn />
        <ChannelFilters
          v-if="openRef && !entriesLoading && !entriesFailed"
          v-model:kind="bouquetKind"
          v-model:origin="bouquetOrigin"
          v-model:access="bouquetAccess"
          :access-unknown="payUnknown"
          class="mt-3"
        >
          <span
            v-if="filtersActive && !editing"
            class="ms-auto text-[12.5px] text-faint"
            aria-live="polite"
          >
            {{
              t("channels.filter.shown", {
                n: shownEntries.length,
                total: channelEntries.length,
              })
            }}
          </span>
        </ChannelFilters>
        <p
          v-if="duplicateNames.length && !editing"
          class="mt-3 rounded-sm border border-line bg-tile px-3 py-2 text-[13px] text-muted"
          data-test="duplicates-hint"
        >
          {{
            t(
              "channels.duplicates.hint",
              { names: duplicateNames.join(", ") },
              duplicateNames.length,
            )
          }}
        </p>
        <p
          v-if="playMessage"
          class="mt-3 text-[13.5px]"
          :class="playFailed ? 'text-warn' : 'text-ok'"
          role="status"
        >
          {{ playMessage }}
        </p>
        <p v-if="entriesLoading" class="mt-4 text-[14px] text-muted">
          {{ t("common.loading") }}
        </p>
        <p v-else-if="entriesFailed" class="mt-4 text-[14px] text-muted">
          <ErrorText />
        </p>
        <BouquetDraftEditor
          v-else-if="editing && currentBouquet"
          class="mt-4"
          :bouquet="currentBouquet"
          :entries="entries"
          :revision="entriesRevision"
          :bouquets="bouquets"
          :sort-all="startSort"
          :start-with="startWith"
          :kind-filter="bouquetKind"
          :origin-filter="bouquetOrigin"
          :access-filter="bouquetAccess"
          @cancel="editing = false"
          @dirty="draftDirty = $event"
          @done="editDone"
          @find="goFind"
        />
        <p
          v-else-if="
            entries.length && filtersActive && shownEntries.length === 0
          "
          class="mt-4 text-[14px] text-muted"
          data-test="filter-empty"
        >
          <template v-if="bouquetOrigin === 'iptv'">
            {{ t("channels.filter.emptyIptv") }}
            <RouterLink to="/iptv" class="text-accent hover:underline">{{
              t("channels.filter.openIptv")
            }}</RouterLink>
          </template>
          <template v-else>{{ t("channels.filter.none") }}</template>
        </p>
        <ol v-else-if="entries.length" class="mt-4 flex flex-col">
          <li
            v-for="(e, i) in shownEntries"
            :key="i"
            class="border-b border-line-soft last:border-none"
          >
            <h3
              v-if="e.marker"
              class="pb-1 pt-4 text-[12.5px] font-semibold text-faint"
            >
              {{ e.name }}
            </h3>
            <div v-else class="flex min-h-[52px] items-center gap-3 py-2">
              <span
                class="w-6 shrink-0 text-end text-[12px] tabular-nums text-faint"
                >{{ number(entries.indexOf(e)) }}</span
              >
              <button
                type="button"
                class="flex w-12 shrink-0 items-center justify-center rounded-sm py-1 hover:bg-tile-2 below-md:min-h-11"
                :aria-label="t('channels.logo.tap', { name: e.name })"
                data-test="row-picture"
                @click="readSheet = e"
              >
                <ChannelLogo
                  source="channels"
                  :service-reference="e.ref"
                  :service-name="e.name"
                  :height="22"
                />
              </button>
              <span class="min-w-0 flex-1">
                <span class="flex items-center gap-1.5">
                  <button
                    type="button"
                    class="min-w-0 truncate text-start text-[14.5px] text-text hover:underline"
                    data-test="row-open"
                    @click="readSheet = e"
                  >
                    {{ e.name }}
                  </button>
                  <QualityBadge :quality="e.quality" />
                  <StreamBadge
                    :stream="e.stream"
                    :source="e.source"
                    :vavoo="e.vavoo"
                  />
                  <AccessBadges :pay="e.pay" :locked="e.locked" />
                </span>
                <span
                  v-if="e.now"
                  class="block truncate text-[12.5px] text-muted"
                  >{{ e.now.title }}</span
                >
                <RouterLink
                  v-if="e.stream"
                  to="/iptv"
                  class="text-[12.5px] text-accent hover:underline"
                  data-test="manage-iptv"
                  >{{ t("channels.stream.manage") }}</RouterLink
                >
              </span>
              <button
                v-if="e.stream"
                type="button"
                class="shrink-0 rounded-sm px-2.5 py-1.5 text-[13px] text-accent hover:bg-tile-2 disabled:opacity-50"
                :disabled="playing === e.ref"
                :aria-label="t('channels.stream.playNamed', { name: e.name })"
                @click="playOnTv(e)"
              >
                {{ t("channels.stream.play") }}
              </button>
            </div>
          </li>
        </ol>

        <ChannelSyncPanel
          v-if="editor && !editing && boxes.multi"
          @done="afterChange(t('channels.sync.saved'))"
        />
      </template>
    </section>

    <!-- Sender finden: the whole list of the box, tick, take into a bouquet (R2). -->
    <section v-else-if="tab === 'find'" class="mt-4 flex flex-1 flex-col">
      <ChannelFinder
        :bouquets="bouquets"
        :pay-unknown="payUnknown"
        :query="query"
        :satellite="satellite"
        :kind="kind"
        :origin="origin"
        :restore="finderSaved"
        @filters="finderSaved = $event"
        @details="sheetFor = $event"
        @done="findDone"
      />
    </section>

    <!-- Picons -->

    <!-- Tools (Werkzeuge): Logos, Export & Import, History, Check, Copy from another box (only with several boxes) and, read only, Satellites. -->
    <section v-else class="mt-4" data-test="tools">
      <div class="mb-4 flex flex-wrap gap-2" role="group" :aria-label="t('channels.tools.label')">
        <button
          v-for="sec in visibleSections"
          :key="sec"
          type="button"
          class="rounded-full border px-3 py-1 text-[13.5px] below-md:min-h-11"
          :class="section === sec ? 'border-accent bg-tile-2 text-text' : 'border-line text-muted hover:text-text'"
          :aria-pressed="section === sec"
          :data-test="`tools-${sec}`"
          @click="$router.replace({ query: { tab: 'tools', section: sec } })"
        >
          {{ t(`channels.tools.${sec}`) }}
        </button>
      </div>
      <p
        v-if="saved"
        class="mb-3 rounded-sm border border-ok bg-tile px-4 py-3 text-[13.5px] text-text"
        role="status"
        data-test="tools-saved"
      >
        {{ saved }}
      </p>
      <ChannelSatellites v-if="section === 'satellites'" />
      <ChannelHistory v-else-if="section === 'history'" :editor="editor" @done="afterChange" />
      <section v-else-if="section === 'export'" data-test="tools-export-section">
        <p v-if="!editor" class="text-[13.5px] text-muted">{{ t("channels.noEditor") }}</p>
        <template v-else>
          <h2 class="text-[15.5px] font-semibold">{{ t("channels.transfer.export") }}</h2>
          <label class="mt-2 flex flex-col gap-0.5 text-[13px]">
            <span class="text-faint">{{ t("channels.transfer.pickBouquet") }}</span>
            <select
              v-model="exportRef"
              class="max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text"
              data-test="export-bouquet"
            >
              <option v-for="b in bouquets" :key="b.ref" :value="b.ref">
                {{ b.name }} · {{ t(`channels.kind.${b.kind}`) }}
              </option>
            </select>
          </label>
          <BouquetTransferSheet
            v-if="exportBouquet"
            :key="'export' + exportBouquet.ref"
            mode="export"
            embedded
            :bouquet="exportBouquet"
            :bouquets="bouquets"
          />
          <h2 class="mt-6 border-t border-line-soft pt-4 text-[15.5px] font-semibold">
            {{ t("channels.transfer.import") }}
          </h2>
          <BouquetTransferSheet
            :key="'import' + importKey"
            mode="import"
            embedded
            :bouquets="bouquets"
            @done="importDone"
          />
        </template>
      </section>
      <ChannelSyncPanel
        v-else-if="section === 'copy' && editor"
        open
        @done="afterChange(t('channels.sync.saved'))"
      />
      <section v-else-if="section === 'check'" data-test="tools-check">
        <h2 class="text-[15.5px] font-semibold">{{ t("channels.check.title") }}</h2>
        <p class="mt-1 text-[13px] text-muted">{{ t("channels.check.intro") }}</p>
        <template v-for="blk in checkBlocks.filter((b) => !b.open)" :key="blk.title">
          <p v-if="checkLoading && !checkLoaded" class="mt-2 text-[14px] text-muted">{{ t("common.loading") }}</p>
          <p v-else-if="checkFailed" class="mt-2 text-[14px] text-muted"><ErrorText /></p>
          <details
            v-for="group in blk.groups"
            :key="group.kind"
            class="mt-3 rounded-sm border border-line bg-tile"
            :data-test="`check-${group.kind}`"
          >
            <summary class="flex cursor-pointer items-center gap-2 px-3 py-2.5">
              <h3 class="text-[15px] font-semibold">{{ t(`channels.check.${group.kind}.title`) }}</h3>
              <span class="rounded-full bg-tile-2 px-2 py-0.5 text-[12px] text-muted">{{ group.items.length }}</span>
            </summary>
            <p class="px-3 pb-1 text-[13px] text-muted">{{ t(`channels.check.${group.kind}.explain`) }}</p>
            <ul class="flex flex-col px-3 pb-2">
              <li
                v-for="(i, n) in group.items.slice(0, shownIssues[group.kind] ?? 25)"
                :key="n"
                class="flex items-center gap-3 border-b border-line-soft py-2 last:border-none"
              >
                <span class="flex w-12 shrink-0 justify-center"
                  ><ChannelLogo source="channels" :service-reference="i.ref" :service-name="i.name" :height="20"
                /></span>
                <span class="min-w-0 flex-1 truncate text-[14px] text-text">{{ i.name }}</span>
                <span class="shrink-0 truncate text-[12.5px] text-faint">{{ i.bouquet }}</span>
              </li>
            </ul>
            <button
              v-if="group.items.length > (shownIssues[group.kind] ?? 25)"
              type="button"
              class="mx-3 mb-3 text-[13px] text-accent hover:underline"
              @click="shownIssues[group.kind] = group.items.length"
            >
              {{ t("channels.check.showAll", { n: group.items.length }) }}
            </button>
          </details>
          <p v-if="checkLoaded && blk.groups.length === 0" class="mt-3 text-[14px] text-muted" data-test="check-allgood">
            {{ t(blk.none) }}
          </p>
        </template>
      </section>
      <template v-else>
      <h2 class="text-[15.5px] font-semibold">
        {{ t("channels.picons.setsTitle") }}
      </h2>
      <p class="mb-3 mt-1 text-[13.5px] text-muted">
        {{ t("channels.picons.explain") }}
      </p>
      <ChannelLogoActive />
      <p v-if="piconsLoading" class="text-[14px] text-muted">
        {{ t("common.loading") }}
      </p>
      <p v-else-if="piconsFailed" class="text-[14px] text-muted">
        <ErrorText />
      </p>
      <p v-else-if="sets.length === 0" class="text-[14px] text-muted">
        {{ t("channels.picons.none") }}
      </p>
      <fieldset v-else :disabled="choosing">
        <legend class="sr-only">{{ t("channels.picons.choose") }}</legend>
        <label
          class="flex cursor-pointer items-center gap-3 border-b border-line-soft py-3"
        >
          <input
            v-model="chosen"
            type="radio"
            name="picon-set"
            value=""
            @change="choose('')"
          />
          <span class="min-w-0 flex-1">
            <span class="block text-[14.5px] text-text">{{
              t("channels.picons.auto")
            }}</span>
            <span class="block text-[12.5px] text-muted">{{
              t("channels.picons.autoHint")
            }}</span>
          </span>
        </label>
        <label
          v-for="s in sets"
          :key="s.path"
          class="flex cursor-pointer items-center gap-3 border-b border-line-soft py-3 last:border-none"
        >
          <input
            v-model="chosen"
            type="radio"
            name="picon-set"
            :value="s.name"
            @change="choose(s.name)"
          />
          <span class="min-w-0 flex-1">
            <span class="block truncate text-[14.5px] text-text">{{
              s.name
            }}</span>
            <span
              class="mt-1 block h-[4px] w-full max-w-[240px] rounded-sm bg-field"
            >
              <span
                class="block h-full rounded-sm bg-accent"
                :style="{
                  width: `${piconTotal ? (s.covered / piconTotal) * 100 : 0}%`,
                }"
              />
            </span>
          </span>
          <span class="shrink-0 text-[12.5px] tabular-nums text-muted">{{
            t("channels.picons.coverage", {
              covered: s.covered,
              total: piconTotal,
            })
          }}</span>
        </label>
      </fieldset>
      <p
        v-if="chooseMessage"
        class="mt-2 text-[13px]"
        :class="chooseFailed ? 'text-warn' : 'text-ok'"
        role="status"
      >
        {{ chooseMessage }}
      </p>

      <!-- Channels without a logo, and the other things the list check finds. -->
      <section
        v-for="blk in checkBlocks.filter((b) => b.open)"
        :key="blk.title"
        class="mt-6 border-t border-line-soft pt-4"
        data-test="logo-missing"
      >
        <h2 class="text-[15.5px] font-semibold">{{ t(blk.title) }}</h2>
        <p class="mt-1 text-[13px] text-muted">{{ t("channels.check.noPicon.scope") }}</p>
        <p
          v-if="checkLoading && !checkLoaded"
          class="mt-2 text-[14px] text-muted"
        >
          {{ t("common.loading") }}
        </p>
        <p v-else-if="checkFailed" class="mt-2 text-[14px] text-muted">
          <ErrorText />
        </p>
        <details
          v-for="group in blk.groups"
          :key="group.kind"
          class="mt-3 rounded-sm border border-line bg-tile"
          :open="blk.open"
        >
          <summary class="flex cursor-pointer items-center gap-2 px-3 py-2.5">
            <h3 class="text-[15px] font-semibold">
              {{
                blk.open
                  ? t(
                      "channels.check.shown",
                      { n: group.items.length },
                      group.items.length,
                    )
                  : t(`channels.check.${group.kind}.title`)
              }}
            </h3>
            <span
              v-if="!blk.open"
              class="rounded-full bg-tile-2 px-2 py-0.5 text-[12px] text-muted"
              >{{ group.items.length }}</span
            >
          </summary>
          <p class="px-3 pb-1 text-[13px] text-muted">
            {{ t(`channels.check.${group.kind}.explain`) }}
          </p>
          <ul class="flex flex-col px-3 pb-2">
            <li
              v-for="(i, n) in group.items.slice(
                0,
                shownIssues[group.kind] ?? 25,
              )"
              :key="n"
              class="border-b border-line-soft last:border-none"
            >
              <div class="flex items-center gap-3 py-2">
                <span class="flex w-12 shrink-0 justify-center"
                  ><ChannelLogo
                    source="channels"
                    :service-reference="i.ref"
                    :service-name="i.name"
                    :height="20"
                /></span>
                <span class="min-w-0 flex-1 truncate text-[14px] text-text">{{
                  i.name
                }}</span>
                <button
                  v-if="group.kind === 'noPicon'"
                  type="button"
                  class="shrink-0 py-2 text-[12.5px] text-accent hover:underline"
                  @click="toggleLogo(`${n}|${i.ref}`, i)"
                >
                  {{ t("channels.logo.choose") }}
                </button>
                <span class="shrink-0 truncate text-[12.5px] text-faint">{{
                  i.bouquet
                }}</span>
              </div>
              <ChannelLogoPicker
                v-if="logoFor?.at === `${n}|${i.ref}`"
                class="mb-2"
                :channel="logoFor"
                @close="logoFor = null"
                @changed="loadCheck()"
              />
            </li>
          </ul>
          <button
            v-if="group.items.length > (shownIssues[group.kind] ?? 25)"
            type="button"
            class="mx-3 mb-3 text-[13px] text-accent hover:underline"
            @click="shownIssues[group.kind] = group.items.length"
          >
            {{ t("channels.check.showAll", { n: group.items.length }) }}
          </button>
        </details>
        <p
          v-if="checkLoaded && blk.groups.length === 0"
          class="mt-2 text-[14px] text-muted"
        >
          {{ t(blk.none) }}
        </p>
      </section>
      <!-- One channel's logo, chosen by hand: the online search comes first in the picker, above the sets (docs/IPTV_REWORK.md §3). -->
      <section class="mt-6 border-t border-line-soft pt-4" data-test="logo-single">
        <h2 class="text-[15.5px] font-semibold">
          {{ t("channels.logo.perChannel") }}
        </h2>
        <p class="mt-1 text-[13px] text-muted">
          {{ t("channels.logo.perChannelHint") }}
        </p>
        <input
          v-model="logoQuery"
          type="search"
          :placeholder="t('channels.logo.searchChannel')"
          class="mt-3 w-full rounded-sm border border-line bg-field px-3 py-2 text-[15px] text-text"
        />
        <ul class="mt-2 flex flex-col">
          <li
            v-for="c in logoMatches"
            :key="c.ref"
            class="border-b border-line-soft last:border-none"
          >
            <div class="flex min-h-[48px] items-center gap-3 py-2">
              <span class="flex w-12 shrink-0 justify-center"
                ><ChannelLogo
                  source="channels"
                  :service-reference="c.ref"
                  :service-name="c.name"
                  :height="22"
              /></span>
              <span class="min-w-0 flex-1 truncate text-[14.5px] text-text">{{
                c.name
              }}</span>
              <button
                type="button"
                class="shrink-0 text-[12.5px] text-accent hover:underline"
                @click="toggleLogo(c.ref, c)"
              >
                {{ t("channels.logo.choose") }}
              </button>
            </div>
            <ChannelLogoPicker
              v-if="logoFor?.at === c.ref"
              class="mb-2"
              :channel="logoFor"
              @close="logoFor = null"
            />
          </li>
        </ul>
      </section>
      </template>
    </section>

    <!-- The one sheet of a channel, here without the draft: what changes a bouquet goes through Edit. -->
    <ChannelSideSheet
      v-if="readSheet"
      :key="readSheet.ref"
      :row="readRow(readSheet)"
      :number="entries.indexOf(readSheet) + 1"
      :count="entries.filter((x) => !x.marker).length"
      :bouquet-ref="openRef"
      readonly
      @close="readSheet = null"
      @edit="readSheet = null; startEditing()"
      @identity="editFromSheet('identity')"
      @stream="editFromSheet('stream')"
      @lock="editFromSheet('lock')"
    />

    <IptvEntrySheet
      v-if="sheetFor"
      :key="sheetFor.ref"
      :entry="sheetFor"
      @close="sheetFor = null"
      @changed="sheetChanged"
      @message="sheetMessage"
    />
  </div>
</template>

<script setup lang="ts">
import ChannelLogoActive from "@/components/channels/ChannelLogoActive.vue";
import TabBar from "@/components/TabBar.vue";
import { useHubLabel } from "@/composables/useHubLabel";
import { computed, defineComponent, h, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from "vue-router";
import { useI18n } from "vue-i18n";
import Icon from "@/components/Icon.vue";
import DropdownMenu from "@/components/DropdownMenu.vue";
import ErrorText from "@/components/ErrorText.vue";
import ChannelLogo from "@/components/guide/ChannelLogo.vue";
import PlanPreview from "@/components/PlanPreview.vue";
import { useBoxesStore } from "@/stores/boxes";
import ChannelSyncPanel from "@/components/channels/ChannelSyncPanel.vue";
import BouquetDraftEditor from "@/components/channels/BouquetDraftEditor.vue";
import BouquetTransferSheet from "@/components/channels/BouquetTransferSheet.vue";
import ChannelLogoPicker from "@/components/channels/ChannelLogoPicker.vue";
import ChannelSideSheet from "@/components/channels/ChannelSideSheet.vue";
import type { DraftRow } from "@/lib/bouquetDraft";
import ChannelFilters from "@/components/channels/ChannelFilters.vue";
import ChannelFinder from "@/components/channels/ChannelFinder.vue";
import type { FinderFilters } from "@/lib/finder";
import StreamBadge from "@/components/channels/StreamBadge.vue";
import AccessBadges from "@/components/channels/AccessBadges.vue";
import VavooProxyLine from "@/components/channels/VavooProxyLine.vue";
import {
  filtersFromQuery,
  passes,
  type AccessFilter,
  type KindFilter,
  type OriginFilter,
} from "@/lib/channelFilters";
import IptvEntrySheet from "@/components/channels/IptvEntrySheet.vue";
import { useChannelChange } from "@/components/channels/useChannelChange";
import ChannelSatellites from "@/components/channels/ChannelSatellites.vue";
import ChannelHistory from "@/components/channels/ChannelHistory.vue";
import { api } from "@/api/client";
import { useFriendlyError } from "@/composables/useFriendlyError";
import { usePlanError } from "@/composables/usePlanError";
import type {
  BouquetEntry,
  ChannelAccess,
  ChannelBouquet,
  ChannelSatellite,
  ChannelInfo,
  ChannelIssue,
  PiconSet,
  Plan,
} from "@/api/types";

// Three tabs (docs/CHANNEL_PROGRESS.md, R1): the bouquets, finding channels, the tools.
const TABS = ["bouquets", "find", "tools"] as const;
const SECTIONS = ["logos", "export", "history", "check", "copy", "satellites"] as const;
const tabItems = computed(() =>
  TABS.map((id) => ({
    id,
    label: t(`channels.tabs.${id}`),
    to: { query: { tab: id } },
  })),
);
type Tab = (typeof TABS)[number];
type Section = (typeof SECTIONS)[number];

const { t, locale } = useI18n();
const boxes = useBoxesStore();
const { hubTitle } = useHubLabel();
const { friendly } = useFriendlyError();
const { planErrorMessage } = usePlanError();
const { describeChange } = useChannelChange();
const route = useRoute();
const router = useRouter();
// The old tab addresses still land somewhere sensible: Logos, History and
// Satellites became sections of Tools; Table went (its CSV export lives under
// a bouquet's More → Export).
const OLD_TABS: Record<string, { tab: Tab; section?: Section }> = {
  picons: { tab: "tools", section: "logos" },
  check: { tab: "tools", section: "check" },
  history: { tab: "tools", section: "history" },
  satellites: { tab: "tools", section: "satellites" },
  table: { tab: "bouquets" },
};
const tab = computed<Tab>(() => {
  const q = String(route.query.tab ?? "");
  if (OLD_TABS[q]) return OLD_TABS[q].tab;
  return (TABS as readonly string[]).includes(q) ? (q as Tab) : "bouquets";
});
// "Copy from another box" is there only with more than one box set up.
const visibleSections = computed(() =>
  SECTIONS.filter((sec) => sec !== "copy" || boxes.multi),
);
const section = computed<Section>(() => {
  const old = OLD_TABS[String(route.query.tab ?? "")]?.section;
  const q = String(route.query.section ?? "");
  const want = (SECTIONS as readonly string[]).includes(q)
    ? (q as Section)
    : (old ?? "logos");
  return visibleSections.value.includes(want) ? want : "logos";
});

// "HD"/"UHD" next to a channel's name; nothing for SD and radio.
const QualityBadge = defineComponent({
  props: { quality: { type: String, default: "" } },
  setup(props) {
    return () =>
      props.quality === "hd" || props.quality === "uhd"
        ? h(
            "span",
            {
              class:
                "shrink-0 rounded-sm border border-line px-1 text-[10.5px] font-semibold text-muted",
            },
            props.quality.toUpperCase(),
          )
        : null;
  },
});

// --- bouquets ---------------------------------------------------------------
// The old link ?kind=iptv (and ?kind=tv, ?origin=…) filters the bouquet it opens on; a link to
// the finder or the tools leaves the bouquet's filters alone.
const bouquetStart = route.query.tab === "find" || route.query.tab === "tools" ? null : filtersFromQuery(route.query);
const bouquetKind = ref<KindFilter>(bouquetStart?.kind ?? "all");
const bouquetOrigin = ref<OriginFilter>(bouquetStart?.origin ?? "all");
const bouquetAccess = ref<AccessFilter>("all");
// What the box's files said: without the service database no channel can be called free or pay.
const accessInfo = ref<ChannelAccess | null>(null);
const payUnknown = computed(
  () => accessInfo.value !== null && !accessInfo.value.payKnown,
);
async function loadAccess() {
  try {
    accessInfo.value = await api.channels.access();
  } catch {
    accessInfo.value = null;
  }
}
// The picture of a row that is open for choosing another one.
const readSheet = ref<BouquetEntry | null>(null);
function readRow(e: BouquetEntry): DraftRow {
  return { key: e.ref, ref: e.ref, name: e.name, quality: e.quality, stream: e.stream, source: e.source, vavoo: e.vavoo, pay: e.pay, locked: e.locked };
}
const bouquets = ref<ChannelBouquet[]>([]);
const editor = ref(true);
const bouquetsLoading = ref(true);
const bouquetsFailed = ref(false);
const openRef = ref("");
const entries = ref<BouquetEntry[]>([]);
// The revision of the open bouquet as read; an editor draft is made from it.
const entriesRevision = ref("");
const entriesLoading = ref(false);
const entriesFailed = ref(false);
// The entries the filters let through. An entry is of its bouquet's kind; a
// heading belongs to no kind or origin, so it shows only without a filter.
const filtersActive = computed(
  () =>
    bouquetKind.value !== "all" ||
    bouquetOrigin.value !== "all" ||
    bouquetAccess.value !== "all",
);
const channelEntries = computed(() => entries.value.filter((e) => !e.marker));
const shownEntries = computed(() => {
  if (!filtersActive.value) return entries.value;
  const kindOfBouquet =
    bouquets.value.find((b) => b.ref === openRef.value)?.kind ?? "tv";
  return entries.value.filter(
    (e) =>
      !e.marker &&
      passes(
        { kind: kindOfBouquet, stream: e.stream, pay: e.pay },
        bouquetKind.value,
        bouquetOrigin.value,
        bouquetAccess.value,
      ),
  );
});

async function loadBouquets() {
  bouquetsLoading.value = true;
  bouquetsFailed.value = false;
  try {
    const res = await api.channels.bouquets();
    bouquets.value = res.bouquets;
    editor.value = res.editor;
    if (!openRef.value && res.bouquets.length)
      await openBouquet(res.bouquets[0].ref);
  } catch {
    bouquetsFailed.value = true;
  } finally {
    bouquetsLoading.value = false;
  }
}

// The names that stand twice in the open bouquet (the finder of the old Tidy up
// sheet, shown as a hint now): empty when there is nothing to say.
const duplicateNames = ref<string[]>([]);
async function loadDuplicates(ref: string) {
  duplicateNames.value = [];
  try {
    const res = await api.channels.tidyDuplicates([ref]);
    if (ref !== openRef.value) return;
    const names = new Set<string>();
    for (const g of res.groups) for (const e of g.entries) if (e.keep) names.add(e.name);
    duplicateNames.value = [...names];
  } catch {
    duplicateNames.value = [];
  }
}

// Which load is the latest: an answer for an earlier bouquet that arrives late
// must not replace the rows (or the loading and error state) of the bouquet
// selected since — the editor starts from these rows.
let openSeq = 0;
async function openBouquet(ref: string) {
  openRef.value = ref;
  const seq = ++openSeq;
  void loadDuplicates(ref);
  entriesLoading.value = true;
  entriesFailed.value = false;
  try {
    const res = await api.channels.bouquet(ref);
    if (seq !== openSeq) return;
    entries.value = res.entries;
    entriesRevision.value = res.revision ?? "";
  } catch {
    if (seq === openSeq) entriesFailed.value = true;
  } finally {
    if (seq === openSeq) entriesLoading.value = false;
  }
}

// A channel's place in its bouquet, headings not counted — the number the
// remote uses.
const numbers = computed(() => {
  let n = 0;
  return entries.value.map((e) => (e.marker ? 0 : ++n));
});
const number = (i: number) => numbers.value[i] || "";
const currentBouquet = computed(() =>
  bouquets.value.find((b) => b.ref === openRef.value),
);

// --- editing (C2) -----------------------------------------------------------
const editing = ref(false);
// A draft that is not written yet is not lost silently: leaving the page, switching the tab or
// reloading asks first (the editor tells whether it holds changes).
const draftDirty = ref(false);
const leaveOk = () => !draftDirty.value || window.confirm(t("channels.edit.leaveBody"));
onBeforeRouteLeave(() => leaveOk());
onBeforeRouteUpdate((to, from) => to.query.tab === from.query.tab || leaveOk());
function warnUnload(e: BeforeUnloadEvent) {
  if (draftDirty.value) e.preventDefault();
}
onMounted(() => window.addEventListener("beforeunload", warnUnload));
onBeforeUnmount(() => window.removeEventListener("beforeunload", warnUnload));
const saved = ref("");

// Internet channels (N2) play through enigma2's own player: starting one is
// a zap to its reference, like any channel.
const playing = ref("");
const playMessage = ref("");
const playFailed = ref(false);

async function playOnTv(e: BouquetEntry) {
  playing.value = e.ref;
  playMessage.value = "";
  try {
    await api.control.zap(e.ref);
    playFailed.value = false;
    playMessage.value = t("channels.stream.playing", { name: e.name });
  } catch (err) {
    playFailed.value = true;
    playMessage.value = friendly(err).text;
  } finally {
    playing.value = "";
  }
}

// The channel sheet of an internet entry (from a bouquet or the IPTV filter).
const sheetFor = ref<{ ref: string; name: string; vavoo?: boolean } | null>(null);
function sheetChanged() {
  void afterChange(t("channels.edit.saved"));
}
function sheetMessage(text: string, failed: boolean) {
  playMessage.value = text;
  playFailed.value = failed;
}

// "Sort" in a bouquet's More opens the editor with the sort dialog.
const startSort = ref(false);
// The read-only sheet's stream, lock and identity go into edit mode with that dialog open on the entry.
const startWith = ref<{ do: "stream" | "lock" | "identity"; ref: string } | null>(null);
function editFromSheet(what: "stream" | "lock" | "identity") {
  const entry = readSheet.value;
  readSheet.value = null;
  startEditing();
  startWith.value = entry ? { do: what, ref: entry.ref } : null;
}
function startEditing(how: "" | "sort" = "") {
  saved.value = "";
  startSort.value = how === "sort";
  startWith.value = null;
  editing.value = true;
}

async function afterChange(message: string) {
  editing.value = false;
  saved.value = message;
  checkLoaded.value = false;
  allLoaded.value = false;
  await loadBouquets();
  if (openRef.value && bouquets.value.some((b) => b.ref === openRef.value))
    await openBouquet(openRef.value);
  else if (bouquets.value.length) await openBouquet(bouquets.value[0].ref);
  void loadCheck();
}

// Export and import of a bouquet (B4): one sheet at a time.
const tool = ref<{ kind: "export" | "import"; id: number } | null>(
  null,
);
let toolId = 0;
function openTool(kind: "export" | "import") {
  saved.value = "";
  bouquetForm.value = null;
  tool.value = tool.value?.kind === kind ? null : { kind, id: ++toolId };
}
function toolDone(message: string) {
  tool.value = null;
  void afterChange(message);
}

// Tools > Export & Import: any bouquet, not only the open one.
const pickedExport = ref("");
const exportBouquet = computed(
  () =>
    bouquets.value.find((b) => b.ref === pickedExport.value) ??
    bouquets.value[0],
);
// The select always shows the bouquet that is exported (the first until one is picked).
const exportRef = computed({
  get: () => exportBouquet.value?.ref ?? "",
  set: (v: string) => {
    pickedExport.value = v;
  },
});
const importKey = ref(0);
function importDone(message: string) {
  importKey.value++;
  void afterChange(message);
}

// "Add channels" in the bar leads to Sender finden.
function goFind() {
  editing.value = false;
  void router.push({ query: { tab: "find" } });
}

function editDone() {
  void afterChange(t("channels.edit.saved"));
}

// Creating, renaming, deleting a bouquet.
interface BouquetForm {
  action: "create" | "rename" | "delete";
  name: string;
  kind: "tv" | "radio";
  plan?: Plan;
  busy: boolean;
  error: string;
}
const bouquetForm = ref<BouquetForm | null>(null);

function startBouquetAction(action: BouquetForm["action"]) {
  saved.value = "";
  const b = currentBouquet.value;
  bouquetForm.value = {
    action,
    name: action === "rename" ? (b?.name ?? "") : "",
    kind: action === "create" ? "tv" : (b?.kind ?? "tv"),
    busy: false,
    error: "",
  };
}

async function reviewBouquetAction() {
  const f = bouquetForm.value;
  if (!f) return;
  f.busy = true;
  f.error = "";
  try {
    f.plan = (
      await api.channels.planBouquets(
        f.action,
        f.kind,
        f.action === "create" ? "" : openRef.value,
        f.name.trim(),
      )
    ).plan;
  } catch (err) {
    f.error = planErrorMessage(err);
  } finally {
    f.busy = false;
  }
}

async function applyBouquetAction() {
  const f = bouquetForm.value;
  if (!f?.plan) return;
  f.busy = true;
  f.error = "";
  try {
    await api.plans.apply(f.plan.id);
    if (f.action === "delete") openRef.value = "";
    bouquetForm.value = null;
    await afterChange(t("channels.edit.saved"));
  } catch (err) {
    f.error = planErrorMessage(err);
    f.busy = false;
  }
}

// --- find -------------------------------------------------------------------
const all = ref<ChannelInfo[]>([]);
const since = ref(0);
const allLoading = ref(false);
const allFailed = ref(false);
const allLoaded = ref(false);
// A search result opens the list with the channel's name already typed in.
const query = ref(typeof route.query.q === "string" ? route.query.q : "");
// The finder's own search and filters, kept while another tab is open (W22);
// a new search result or satellite link starts it afresh.
const finderSaved = ref<FinderFilters | null>(null);
watch(
  () => route.query.q,
  (q) => {
    if (typeof q === "string") {
      query.value = q;
      finderSaved.value = null;
    }
  },
);
watch(
  () => route.query.satellite,
  () => (finderSaved.value = null),
);
// IPTV: the internet channels of the bouquets; TV and Radio: the box's own lists.
// The two filters replace the old exclusive IPTV / Radio / TV switch; the old
// ?kind=iptv link still lands on "IPTV" (lib/channelFilters.ts).
const initial = filtersFromQuery(route.query);
const kind = ref<KindFilter>(initial.kind);
const origin = ref<OriginFilter>(initial.origin);
// ?satellite= comes from the Satellites tab (its services link); it is the finder's Empfang.
const satellite = ref(
  typeof route.query.satellite === "string" ? route.query.satellite : "",
);
const satellites = ref<ChannelSatellite[]>([]);

async function loadAll(refresh = false) {
  allLoading.value = true;
  allFailed.value = false;
  try {
    const res = await api.channels.all(refresh, true);
    all.value = res.channels;
    since.value = res.since;
    satellites.value = res.satellites ?? [];
    allLoaded.value = true;
  } catch {
    allFailed.value = true;
  } finally {
    allLoading.value = false;
  }
}

// The finder (ChannelFinder.vue) took channels into a bouquet: the lists are stale.
async function findDone() {
  checkLoaded.value = false;
  allLoaded.value = false;
  await loadBouquets();
  // The bouquet that is open (and the editor's starting rows) must show what
  // the finder added (review finding F-035).
  if (openRef.value && bouquets.value.some((b) => b.ref === openRef.value))
    await openBouquet(openRef.value);
}

// --- check ------------------------------------------------------------------
const issues = ref<ChannelIssue[]>([]);
const checkLoading = ref(false);
const checkFailed = ref(false);
const checkLoaded = ref(false);

async function loadCheck() {
  checkLoading.value = true;
  checkFailed.value = false;
  try {
    issues.value = (await api.channels.check()).issues;
    checkLoaded.value = true;
  } catch {
    checkFailed.value = true;
  } finally {
    checkLoading.value = false;
  }
}

const ISSUE_ORDER = ["gone", "duplicate", "noEpg", "noPicon"] as const;
const issueGroups = computed(() =>
  ISSUE_ORDER.map((kind) => ({
    kind,
    items: issues.value.filter((i) => i.kind === kind),
  })).filter((g) => g.items.length > 0),
);
// Logos first and open; the rest of the list check below, closed.
const checkBlocks = computed(() => [
  {
    title: "channels.check.noPicon.title",
    none: "channels.check.noneNoPicon",
    open: true,
    groups: issueGroups.value.filter((g) => g.kind === "noPicon"),
  },
  {
    title: "channels.check.others",
    none: "channels.check.allGood",
    open: false,
    groups: issueGroups.value.filter((g) => g.kind !== "noPicon"),
  },
]);

// --- picons -----------------------------------------------------------------
const sets = ref<PiconSet[]>([]);
const piconTotal = ref(0);
const chosen = ref("");
const piconsLoading = ref(false);
const piconsFailed = ref(false);
const piconsLoaded = ref(false);
const choosing = ref(false);
const chooseMessage = ref("");
const chooseFailed = ref(false);

async function loadPicons() {
  piconsLoading.value = true;
  piconsFailed.value = false;
  try {
    const res = await api.channels.picons();
    sets.value = res.sets;
    piconTotal.value = res.total;
    chosen.value = res.chosen;
    piconsLoaded.value = true;
  } catch {
    piconsFailed.value = true;
  } finally {
    piconsLoading.value = false;
  }
}

async function choose(name: string) {
  choosing.value = true;
  chooseMessage.value = "";
  try {
    await api.channels.choosePicons(name);
    chooseFailed.value = false;
    chooseMessage.value = t("channels.picons.saved");
  } catch (err) {
    chooseFailed.value = true;
    chooseMessage.value = friendly(err).text;
  } finally {
    choosing.value = false;
  }
}

// Each tab loads when first shown.
// --- a logo chosen by hand for one channel ------------------------------------
const shownIssues = ref<Record<string, number>>({});
const logoFor = ref<{ at: string; ref: string; name: string } | null>(null);
const logoQuery = ref("");
function toggleLogo(at: string, c: { ref: string; name: string }) {
  logoFor.value =
    logoFor.value?.at === at ? null : { at, ref: c.ref, name: c.name };
}
// Channels matching what was typed; nothing until something is.
const logoMatches = computed(() => {
  const q = logoQuery.value.trim().toLocaleLowerCase(locale.value);
  if (!q) return [];
  return all.value
    .filter(
      (c) =>
        !c.gone &&
        !c.stream &&
        c.name.toLocaleLowerCase(locale.value).includes(q),
    )
    .slice(0, 12);
});

function loadTab() {
  const t = tab.value;
  const logos = t === "tools" && section.value === "logos";
  const check = t === "tools" && section.value === "check";
  if (logos && !allLoaded.value) void loadAll();
  if (logos && !piconsLoaded.value) void loadPicons();
  if ((logos || check) && !checkLoaded.value) void loadCheck();
}
watch([tab, section], loadTab);
onMounted(() => {
  void loadBouquets();
  void loadAccess();
  loadTab();
});
</script>

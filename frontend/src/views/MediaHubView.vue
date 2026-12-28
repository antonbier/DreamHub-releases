<!--
  MediaHub's real screen (ROADMAP.md, "v1 — hubs"; docs/archive/V1_PLAN.md, WP4).

  Recordings are browsed folder by folder (GET /api/v1/media/movies?dir=) —
  the box keeps most of them in subfolders (SerienRecorder's series folders,
  hand-made "Film/…" trees), and walking the whole tree through WebControl
  takes tens of seconds while blocking enigma2 (ARCHITECTURE.md).

  File operations — rename, move to trash, restore, delete for good — each
  go through a preview (PlanPreview) and are refused while a recording is
  being written or played. They only exist when DreamHub runs on the box
  (`fileOps.available`); elsewhere browsing still works and one quiet line
  says why the actions are missing. The trash follows AdvancedMovieSelection's
  convention, so it's the same trash the TV's wastebasket shows.

  The status banner and the content are independent (see HubView): a
  degraded MediaHub (optional TMDB missing) still browses fine.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="recordings" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('media', 'hub.media') }}</h1>
    </div>
    <p class="mt-1 text-[13.5px] text-muted">{{ t('media.intro') }}</p>

    <HubStatusBanner :item="item" />

    <template v-if="!item || item.status !== 'unavailable'">
      <section v-if="disks.length > 0" class="mt-5 flex flex-col gap-3 rounded-sm border border-line bg-tile p-4">
        <div v-for="(disk, i) in disks" :key="i">
          <div class="mb-1 flex items-baseline justify-between gap-2 text-[13px]">
            <span class="text-text">{{ disk.model }}</span>
            <span class="text-muted">{{ t('media.diskFree', { free: formatBoxSize(disk.freeText, locale), capacity: formatBoxSize(disk.capacityText, locale) }) }}</span>
          </div>
          <div class="h-1.5 overflow-hidden rounded-full bg-line-soft">
            <div
              class="h-full rounded-full"
              :class="disk.usedPercent != null && disk.usedPercent >= 90 ? 'bg-warn' : 'bg-accent'"
              :style="{ width: (disk.usedPercent ?? 0) + '%' }"
            />
          </div>
        </div>
      </section>

      <TabBar class="mt-5" :model-value="activeTab" :items="tabs" @update:model-value="(id) => switchTab(id as TabId)" />

      <p v-if="notice" class="mt-4 text-[13.5px] text-ok" role="status">
        {{ notice }}
        <!-- After a batch rename: Kodi's files for the recordings just renamed (R6) -->
        <button
          v-if="kodiOffer.paths.length && kodiOffer.notice === notice && suggestSources.tmdb && !kodiOpen"
          type="button"
          class="ms-2 rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2"
          data-testid="kodi-after-rename"
          @click="openKodi(kodiOffer.paths)"
        >
          {{ t('media.kodi.afterRename') }}
        </button>
        <!-- After trashing or restoring: where the recording went -->
        <button
          v-if="noticeTo && noticeTo.notice === notice"
          type="button"
          class="ms-2 rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2"
          data-testid="notice-to"
          @click="switchTab(noticeTo.tab)"
        >
          {{ noticeTo.tab === 'trash' ? t('media.showTrash') : t('media.showRecordings') }}
        </button>
        <!-- After a move: open the folder the recordings went to -->
        <button
          v-if="noticeDir && noticeDir.notice === notice"
          type="button"
          class="ms-2 rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2"
          data-testid="notice-dir"
          @click="navigate(noticeDir.dir)"
        >
          {{ t('media.move.openFolder') }}
        </button>
      </p>

      <!-- The latest batch rename can be undone for a day (R3) -->
      <div v-if="undoBatch && fileOpsAvailable && activeTab === 'recordings'" class="mt-4">
        <UndoRenamePreview v-if="undoOpen" :id="undoBatch.id" :kind="undoBatch.kind" @cancel="undoOpen = false" @done="onUndoDone" />
        <div v-else class="flex flex-wrap items-center gap-3 rounded-sm border border-line-soft px-3 py-2 text-[13.5px]">
          <span class="text-text">
            {{ t(undoBatch.kind === 'move' ? 'media.undo.move.banner' : 'media.undo.banner', { n: undoBatch.recordings, when: formatAgo(undoBatch.at, locale) }, undoBatch.recordings) }}
          </span>
          <button type="button" class="ms-auto rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="undoOpen = true">
            {{ t('media.undo.open') }}
          </button>
        </div>
      </div>

      <!-- Recordings, one folder at a time -->
      <template v-if="activeTab === 'recordings'">
        <nav v-if="folder && breadcrumbs.length > 1" class="mt-4 flex flex-wrap items-center gap-1 text-[13.5px]" :aria-label="t('media.folderPath')">
          <template v-for="(crumb, i) in breadcrumbs" :key="crumb.path">
            <span v-if="i > 0" class="text-faint">/</span>
            <button
              v-if="i < breadcrumbs.length - 1"
              type="button"
              class="rounded-sm px-1 text-accent hover:bg-tile-2"
              @click="navigate(crumb.path)"
            >
              {{ crumb.name }}
            </button>
            <span v-else class="px-1 font-semibold text-text">{{ crumb.name }}</span>
          </template>
        </nav>

        <p v-if="folder && !folder.fileOps.available && can('recordings.manage')" class="mt-2 text-[13px] text-faint">{{ t(`media.fileOps.${folder.fileOps.reason ?? 'notOnBox'}`) }}</p>

        <div ref="previewsEl">
        <!-- Ad detection over a selection runs in the background: its
             progress stays here, even after the selection is cleared. -->
        <div v-if="adsBatch" class="mt-3 flex flex-wrap items-center gap-3 rounded-sm border border-line-soft px-3 py-2 text-[13.5px]" aria-live="polite">
          <span class="text-text">{{ adsBatchText }}</span>
          <button v-if="adsBatchProgress.active > 0" type="button" class="ms-auto rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="stopBatchAds">
            {{ t('media.ads.stop') }}
          </button>
          <button v-else type="button" class="ms-auto rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="adsBatch = null">
            {{ t('media.ads.dismiss') }}
          </button>
        </div>
        <BatchRenamePreview
          v-if="batchOpen"
          class="mt-3"
          :paths="[...selection]"
          :tmdb="suggestSources.tmdb"
          :plex="plexConnected"
          :jellyfin="jellyfinConnected"
          :ai="suggestSources.ai"
          @cancel="batchOpen = false"
          @done="onBatchDone"
        />
        <MovePreview v-if="moveOpen" class="mt-3" :paths="movePaths" :current="folder?.dir" @cancel="moveOpen = false" @done="onMoveDone" />
        <SaveCoversPreview v-if="coversOpen" class="mt-3" :paths="[...selection]" @cancel="coversOpen = false" @done="onCoversDone" />
        <KodiFilesPreview v-if="kodiOpen" class="mt-3" :paths="kodiPaths" @cancel="kodiOpen = false" @done="onKodiDone" />
        <div v-if="bulk" class="mt-3">
          <p v-if="bulk.busy && !bulk.plan" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
          <PlanPreview
            v-else-if="bulk.plan"
            :plan="bulk.plan"
            :confirm-label="t('media.confirmTrash')"
            :busy="bulk.busy"
            :error="bulk.error"
            @confirm="confirmBulk"
            @cancel="bulk = null"
          >
            {{ t('media.bulkTrashPreview', { count: bulk.plan.changes.length }, bulk.plan.changes.length) }}
            <ul class="mt-1.5 list-disc ps-5 text-[13px] text-muted" data-testid="bulk-trash-names">
              <li v-for="n in bulkTrashNames.shown" :key="n">{{ n }}</li>
              <li v-if="bulkTrashNames.more > 0" class="list-none text-faint">{{ t('media.bulkTrashMore', { n: bulkTrashNames.more }) }}</li>
            </ul>
          </PlanPreview>
          <p v-else-if="bulk.error" class="text-[12.5px] text-warn">{{ bulk.error }}</p>
        </div>
        </div>

        <!-- Folders: make one here; the checkboxes below select folders to rename or delete -->
        <div v-if="folder && fileOpsAvailable" class="mt-3 flex flex-wrap items-center gap-2 text-[13.5px]">
          <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="!!folderMode" data-testid="folder-new" @click="openFolderMode('create', [folder.dir])">
            {{ t('media.folders.new') }}
          </button>
          <template v-if="folderSelection.size > 0">
            <span class="text-text">{{ t('media.folders.selected', { count: folderSelection.size }, folderSelection.size) }}</span>
            <button v-if="folderSelection.size === 1" type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="!!folderMode" data-testid="folder-rename" @click="openFolderMode('rename', [...folderSelection])">
              {{ t('media.folders.rename.open') }}
            </button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="!!folderMode" data-testid="folder-delete" @click="openFolderMode('delete', [...folderSelection])">
              {{ t('media.folders.delete.open') }}
            </button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="folderSelection.clear()">{{ t('media.clearSelection') }}</button>
          </template>
        </div>
        <FolderActions v-if="folderMode" :key="folderMode.mode + folderMode.dirs.join('|')" class="mt-3" :mode="folderMode.mode" :dirs="folderMode.dirs" @cancel="folderMode = null" @done="onFolderDone" />

        <ContinueWatching v-if="folder && !folder.parent" :stream-on="streamHubOn" />

        <p v-if="loading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
        <p v-else-if="loadFailed" class="mt-5 text-[14px] text-muted"><ErrorText /></p>
        <template v-else-if="folder">
          <ul v-if="folder.subfolders.length > 0" class="mt-4 flex flex-col">
            <li v-for="sub in folder.subfolders" :key="sub.path" class="border-b border-line-soft last:border-none">
              <div class="flex w-full items-center gap-3">
                <input
                  v-if="fileOpsAvailable"
                  type="checkbox"
                  class="tap h-4 w-4 shrink-0 accent-(--dh-accent)"
                  :checked="folderSelection.has(sub.path)"
                  :aria-label="t('media.folders.select', { name: sub.name })"
                  @change="toggleFolder(sub.path)"
                />
                <button type="button" class="flex min-w-0 flex-1 items-center gap-3 py-2 text-start hover:bg-tile-2" @click="navigate(sub.path)">
                  <Icon name="folder" :size="18" class="shrink-0 text-muted" />
                  <span class="min-w-0 flex-1 truncate text-[14px] text-text">{{ sub.name }}</span>
                </button>
              </div>
            </li>
          </ul>
          <p v-if="folder.movies.length === 0 && folder.subfolders.length === 0" class="mt-5 text-[14px] text-muted">{{ t('media.empty') }}</p>
          <div v-if="folder.movies.length > 1" class="mt-4 flex items-center gap-2 text-[13px]">
            <label for="media-sort" class="text-muted">{{ t('media.sort.label') }}</label>
            <select id="media-sort" v-model="sortBy" class="rounded-sm border border-line bg-field px-2 py-1 text-text" data-testid="media-sort">
              <option value="newest">{{ t('media.sort.newest') }}</option>
              <option value="oldest">{{ t('media.sort.oldest') }}</option>
              <option value="title">{{ t('media.sort.title') }}</option>
              <option value="titleDesc">{{ t('media.sort.titleDesc') }}</option>
            </select>
          </div>
          <ul v-if="folder.movies.length > 0" class="mt-4 flex flex-col">
            <RecordingRow
              v-for="movie in shownMovies"
              :key="movie.filename"
              :movie="movie"
              :time-zone="timeZone"
              :actions="fileOpsAvailable && (movie.isRecording || movie.kind === 'video') && !movie.inUse"
              :selectable="fileOpsAvailable && movie.isRecording && !movie.inUse"
              :selected="selection.has(movie.filename)"
              :state="rowStates[movie.filename] ?? null"
              :ads-running="adsRunning(movie.filename)"
              :sources="suggestSources"
              @toggle="toggle(movie.filename)"
              @open="openMovie = movie"
              @rename="startRename(movie)"
              @move="openMove([movie.filename])"
              @trash="previewTrash(movie)"
              @preview-rename="(name: string, title?: string) => previewRename(movie, name, title)"
              @suggest="(source: SuggestionSource) => suggest(movie, source)"
              @confirm="confirmRow(movie)"
              @cancel="delete rowStates[movie.filename]"
            />
          </ul>
          <!-- A big folder is drawn in steps (3,000 rows at once cost seconds and ~60 MiB):
               scrolling near the end adds the next step by itself, the buttons do it
               for the keyboard and for the browser's Find. -->
          <div v-if="hiddenRows > 0" :ref="setMoreEl" class="mt-3 flex flex-wrap items-center gap-3 text-[13.5px]" data-testid="more-rows">
            <span class="text-muted">{{ t('media.rowsShown', { shown: shownMovies.length, total: folder.movies.length }) }}</span>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-testid="rows-more" @click="showMoreRows">{{ t('media.showMore') }}</button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-testid="rows-all" @click="showAllRows">{{ t('media.showAll') }}</button>
          </div>
        <!-- After the list and pinned to the bottom of the screen: ticking the first row must not push the
             rows down under the pointer. -->
        <MediaSelectionBar
          v-if="selection.size > 0"
          :count="selection.size"
          :can-select-all="selection.size < Math.min(selectableCount, MAX_SELECTION)"
          :busy="!!bulk?.busy || batchOpen || coversOpen || kodiOpen || moveOpen"
          :show-covers="!!suggestSources.tmdb"
          :show-ads="!!adScanOn"
          :ads-starting="adsStarting"
          @clear="selection.clear()"
          @select-all="selectAll"
          @batch="openBatch"
          @move="openMove([...selection])"
          @trash="previewBulkTrash"
          @covers="openCovers"
          @kodi="openKodi([...selection])"
          @ads="startBatchAds"
        />
        </template>
      </template>

      <!-- Trash -->
      <template v-else>
        <p class="mt-4 text-[13px] text-muted">{{ t('media.trashExplain') }}</p>
        <p v-if="trashLoading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
        <p v-else-if="trashError" class="mt-5 text-[14px] text-muted">{{ trashError }}</p>
        <p v-else-if="trash.length === 0" class="mt-5 text-[14px] text-muted">{{ t('media.trashEmpty') }}</p>
        <template v-else>
          <div class="mt-3 flex items-center gap-3 text-[13px]">
            <span class="text-muted">{{ t('media.trashTotal', { count: trash.length, size: formatBytes(trashTotal, locale) }, trash.length) }}</span>
            <button type="button" class="ms-auto rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="previewTrashAction('empty', trash.map((x) => x.path))">
              {{ t('media.emptyTrash') }}
            </button>
          </div>
          <div v-if="trashAction && trashAction.all" class="mt-3">
            <TrashPreview :state="trashAction" @confirm="confirmTrashAction" @cancel="trashAction = null" />
          </div>
          <ul class="mt-3 flex flex-col">
            <li v-for="entry in trash" :key="entry.path" class="border-b border-line-soft last:border-none">
              <!-- Narrow screens: the readable text gets its own full-width line and may wrap (W44); size and actions sit below it. -->
              <div class="group flex items-center gap-3 py-2.5 hover:bg-tile-2 below-sm:flex-wrap below-sm:gap-y-1">
                <span class="min-w-0 flex-1 below-sm:basis-full">
                  <span class="block truncate text-[14px] text-text below-sm:whitespace-normal below-sm:break-words">{{ entry.title }}</span>
                  <span class="block truncate text-[12.5px] text-muted below-sm:whitespace-normal below-sm:break-words">{{ folderOf(entry.originalPath) }}</span>
                </span>
                <span class="shrink-0 whitespace-nowrap font-mono text-[12.5px] tabular-nums text-faint below-sm:me-auto">{{ formatBytes(entry.size, locale) }}</span>
                <button
                  type="button"
                  class="shrink-0 rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile below-sm:min-h-11"
                  :class="{ invisible: trashAction }"
                  :aria-label="t('media.restoreNamed', { title: entry.title })"
                  @click="previewTrashAction('restore', [entry.path])"
                >
                  {{ t('media.restore') }}
                </button>
                <button
                  type="button"
                  class="shrink-0 rounded-sm px-2 py-1 text-[13px] text-onair hover:bg-tile below-sm:min-h-11"
                  :class="{ invisible: trashAction }"
                  :aria-label="t('media.deleteForGoodNamed', { title: entry.title })"
                  @click="previewTrashAction('empty', [entry.path])"
                >
                  {{ t('media.deleteForGood') }}
                </button>
              </div>
              <div v-if="trashAction && !trashAction.all && trashAction.paths[0] === entry.path" class="pb-3">
                <TrashPreview :state="trashAction" @confirm="confirmTrashAction" @cancel="trashAction = null" />
              </div>
            </li>
          </ul>
        </template>
      </template>
    </template>
    <ProgrammeDialog
      v-if="openMovie"
      :title="titleFromFileName(openMovie.title)"
      :service-name="openMovie.serviceName"
      :start="openMovie.time"
      :duration="0"
      when=""
      :now="0"
      :subtitle="movieSubtitle(openMovie)"
      :info="enrich.info(openMovie.title)"
      :recording="openMovie.cover ? openMovie.filename : undefined"
      no-details-key="media.noDetails"
      @close="openMovie = null"
    >
      <section v-if="openMovie.description || openMovie.descriptionExtended" class="mt-4 rounded-sm border border-line-soft bg-bg p-3">
        <h3 class="text-[12.5px] text-faint">{{ t('media.detail.fromRecording') }}</h3>
        <p v-if="openMovie.description" class="mt-1 text-[14px] text-text">{{ openMovie.description }}</p>
        <p v-if="openMovie.descriptionExtended" class="mt-1 whitespace-pre-line text-[13.5px] text-muted">{{ openMovie.descriptionExtended }}</p>
      </section>
      <AdScanPanel
        v-if="openMovie.isRecording && (folder?.adScan || openMovie.ads)"
        :path="openMovie.filename"
        :title="openMovie.title"
        :channel="openMovie.serviceName"
        :length="openMovie.length"
        :can-start="adScanOn && openMovie.inUse !== 'recording'"
        :can-play="streamHubOn"
        :can-trim="fileOpsAvailable && !openMovie.inUse"
        @analysed="(sum: AdSummary) => (openMovie!.ads = sum)"
        @trimmed="onTrimmed"
      />
      <ManualCutPanel
        v-if="openMovie.isRecording && openMovie.filename.endsWith('.ts') && fileOpsAvailable && !openMovie.inUse"
        :path="openMovie.filename"
        :title="openMovie.title"
        :channel="openMovie.serviceName"
        :length="openMovie.length"
        :can-play="streamHubOn"
        @trimmed="onTrimmed"
      />
      <template #actions>
        <div class="flex flex-wrap items-center gap-2">
          <button
            v-if="openMovie.resume"
            type="button"
            class="btn-primary"
            :disabled="playing"
            @click="playOnTv(openMovie, openMovie.resume)"
          >
            {{ played ? t('media.detail.playing') : t('media.detail.continueTv', { at: formatPosition(openMovie.resume) }) }}
          </button>
          <RouterLink
            v-if="openMovie.resume && streamHubOn && openMovie.filename.endsWith('.ts') && resumeShare(openMovie)"
            :to="{ path: '/stream', query: { recording: openMovie.filename, title: openMovie.title, length: openMovie.length, channel: openMovie.serviceName, at: resumeShare(openMovie)!.toFixed(4) } }"
            class="btn-secondary"
          >
            {{ t('media.detail.continueBrowser', { at: formatPosition(openMovie.resume) }) }}
          </RouterLink>
          <button
            type="button"
            :class="openMovie.resume ? 'btn-secondary' : 'btn-primary'"
            :disabled="playing"
            @click="playOnTv(openMovie)"
          >
            {{ played ? t('media.detail.playing') : openMovie.resume ? t('media.detail.playFromStart') : t('media.detail.play') }}
          </button>
          <RouterLink
            v-if="streamHubOn && openMovie.filename.endsWith('.ts')"
            :to="{ path: '/stream', query: { recording: openMovie.filename, title: openMovie.title, length: openMovie.length, channel: openMovie.serviceName } }"
            class="btn-secondary"
          >
            {{ t('media.detail.watchInBrowser') }}
          </RouterLink>
          <button
            v-for="b in playTargets"
            v-show="openMovie.filename.endsWith('.ts')"
            :key="b.id"
            type="button"
            class="btn-secondary"
            :disabled="playing"
            @click="playOnBox(openMovie, b.id)"
          >
            <span aria-hidden="true" class="me-1.5 inline-block size-2 rounded-full align-middle" :style="{ background: `var(--dh-profile-${b.color || 'slate'})` }"></span>{{ t('media.detail.playOnBox', { box: b.name }) }}
          </button>
        </div>
        <p v-if="playedOnBox" class="mt-2 text-[12.5px] text-muted" role="status">{{ t('media.detail.playingOnBox', { box: playedOnBox }) }}</p>
        <p v-if="playError" class="mt-2 text-[12.5px] text-warn">{{ playError }}</p>
      </template>
    </ProgrammeDialog>
  </div>
</template>

<script setup lang="ts">
import TabBar from '@/components/TabBar.vue'
import HubStatusBanner from '@/components/HubStatusBanner.vue'
import { useHubLabel } from '@/composables/useHubLabel'
import ErrorText from '@/components/ErrorText.vue'
import { useAuth } from '@/composables/useAuth'
import { scrollBehavior } from '@/lib/motion'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import ManualCutPanel from '@/components/media/ManualCutPanel.vue'
import AdScanPanel from '@/components/media/AdScanPanel.vue'
import ContinueWatching from '@/components/media/ContinueWatching.vue'
import RecordingRow from '@/components/media/RecordingRow.vue'
import MediaSelectionBar from '@/components/media/MediaSelectionBar.vue'
import TrashPreview from '@/components/media/TrashPreview.vue'
import BatchRenamePreview from '@/components/media/BatchRenamePreview.vue'
import SaveCoversPreview from '@/components/media/SaveCoversPreview.vue'
import KodiFilesPreview from '@/components/media/KodiFilesPreview.vue'
import UndoRenamePreview from '@/components/media/UndoRenamePreview.vue'
import MovePreview from '@/components/media/MovePreview.vue'
import FolderActions from '@/components/media/FolderActions.vue'
import ProgrammeDialog from '@/components/programme/ProgrammeDialog.vue'
import { titleFromFileName } from '@/lib/titles'
import { loadRecordingSort, saveRecordingSort, sortRecordings, type RecordingSort } from '@/lib/recordingSort'
import { MAX_SELECTION, pickForSelectAll } from '@/lib/selectionLimit'
import { adsBatchText as adsBatchLine } from '@/lib/adsBatchText'
import { useEnrichStore } from '@/stores/enrich'
import type { RowState, SuggestSources, TrashActionState } from '@/components/media/types'
import { useNavigationStore } from '@/stores/navigation'
import { useBoxesStore } from '@/stores/boxes'
import { usePlanError } from '@/composables/usePlanError'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatAgo, formatBoxSize, formatBytes, formatMoment, formatPosition } from '@/lib/format'
import type { AdSummary, UndoBatch, Disk, MediaFolder, Movie, Plan, SuggestionSource, TrashItem } from '@/api/types'
import { ACTIVE, cleanPath, useJobsStore } from '@/stores/jobs'

const { t, locale } = useI18n()
const { hubTitle } = useHubLabel()
const navigation = useNavigationStore()
const { planErrorMessage } = usePlanError()
const { timeZone } = useDisplayTimeZone()
const enrich = useEnrichStore()

const item = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.path === '/media'))
// "Watch in the browser" is StreamHub's; offered while it's there.
const streamHubOn = computed(() => {
  const s = navigation.navigation?.sections.flatMap((x) => x.items).find((i) => i.id === 'stream')
  return !!s && s.status !== 'unavailable'
})

const disks = ref<Disk[]>([])
const folder = ref<MediaFolder | null>(null)
const loading = ref(true)
const loadFailed = ref(false)
const notice = ref('')
// Renaming and the trash need the box's files and the profile's permission
// (a viewer just watches; docs/archive/PROFILES_PLAN.md).
const { can } = useAuth()
const fileOpsAvailable = computed(() => can('recordings.manage') && (folder.value?.fileOps.available ?? false))

// --- ad detection (docs/ADSCAN_PLAN.md) --------------------------------------

const jobs = useJobsStore()
// "Detect ads" is offered where it can run and the profile may start it.
const adScanOn = computed(() => can('recordings.manage') && (folder.value?.adScan ?? false))
const adsStarting = ref(false)
// The last batch started from the selection: its jobs' progress.
const adsBatch = ref<{ jobIds: number[]; skipped: number } | null>(null)

function adsRunning(path: string) {
  const j = jobs.latest('media.adscan', path)
  return !!j && ACTIVE.includes(j.state)
}

const adsBatchProgress = computed(() => {
  const ids = adsBatch.value?.jobIds ?? []
  let done = 0
  let active = 0
  let failed = 0
  for (const id of ids) {
    const state = jobs.byId[id]?.state ?? 'queued'
    if (state === 'done') done++
    else if (ACTIVE.includes(state)) active++
    else failed++
  }
  return { done, active, failed, total: ids.length }
})
const adsBatchText = computed(() => {
  const p = adsBatchProgress.value
  const skipped = adsBatch.value?.skipped ?? 0
  return adsBatchLine(t, { ...p, skipped }, p.active > 0 && jobs.blockedBy ? t(`media.ads.waiting.${jobs.blockedBy}`) : undefined)
})

async function startBatchAds() {
  adsStarting.value = true
  try {
    const res = await api.media.adScanStart([...selection])
    const jobIds: number[] = []
    let skipped = 0
    for (const item of res.items) {
      if (!item.jobId) {
        skipped++
        continue
      }
      jobIds.push(item.jobId)
      if (!jobs.byId[item.jobId]) {
        jobs.apply({ id: item.jobId, kind: 'media.adscan', key: item.path, ownerId: 0, state: 'queued', done: 0, total: 0, createdAt: new Date().toISOString() })
      }
    }
    adsBatch.value = { jobIds, skipped }
    selection.clear()
  } catch {
    notice.value = t('media.ads.error.generic')
  } finally {
    adsStarting.value = false
  }
}

// A recording was cut: its length and size changed, and the original is
// in the trash now — reload the folder.
function onTrimmed() {
  if (folder.value) void open(folder.value.dir)
}

function stopBatchAds() {
  for (const id of adsBatch.value?.jobIds ?? []) {
    const state = jobs.byId[id]?.state
    if (state && ACTIVE.includes(state)) void jobs.cancel(id)
  }
}

// A recording in this folder finished its analysis: show its summary in
// the row without reloading the folder (the box's movie list is slow).
watch(
  () =>
    Object.values(jobs.byId)
      .filter((j) => j.kind === 'media.adscan' && j.state === 'done')
      .map((j) => j.id),
  async (doneIds, before) => {
    const fresh = doneIds.filter((id) => !before?.includes(id))
    for (const id of fresh) {
      const path = jobs.byId[id]?.key
      const movie = folder.value?.movies.find((m) => cleanPath(m.filename) === path)
      if (!movie || !path) continue
      try {
        const res = await api.media.adScanResult(path)
        const blocks = res.result.blocks
        movie.ads = {
          blocks: blocks.length,
          seconds: blocks.reduce((s, b) => s + (b.end - b.start), 0),
          uncertain: blocks.filter((b) => b.uncertain).length || undefined,
        }
      } catch {
        // The row keeps what it had.
      }
    }
  },
)

// --- tabs -------------------------------------------------------------------

type TabId = 'recordings' | 'trash'
const activeTab = ref<TabId>('recordings')
const tabs = computed(() => {
  const list: { id: TabId; label: string }[] = [{ id: 'recordings', label: t('media.tabRecordings') }]
  // The trash is a file-system view: only where file operations work.
  if (fileOpsAvailable.value) list.push({ id: 'trash', label: t('media.tabTrash') })
  return list
})
// A link beside the notice to the tab where the change can be seen (or undone).
const noticeTo = ref<{ notice: string; tab: TabId } | null>(null)
function switchTab(id: TabId) {
  activeTab.value = id
  notice.value = ''
  if (id === 'trash') void loadTrash()
  else trashSeq++ // an answer still on its way belongs to a tab that was left (W45)
}

// --- folders ----------------------------------------------------------------

// Breadcrumbs from the root folder down to the open one; the root is shown
// as "Recordings" rather than its path.
const breadcrumbs = computed(() => {
  const f = folder.value
  if (!f) return []
  const crumbs = [{ path: f.root, name: t('media.rootFolder') }]
  let path = f.root
  for (const part of f.dir.slice(f.root.length).split('/').filter(Boolean)) {
    path += part + '/'
    crumbs.push({ path, name: part })
  }
  return crumbs
})

// ?open=<file> (the library's unmatched list, a read "ads found" message)
// opens that recording's details, once, in the folder that is shown. A file
// that is not there opens nothing.
function openWanted() {
  const want = typeof route.query.open === 'string' ? route.query.open : ''
  if (!want) return
  // The box reports some paths with a doubled leading slash.
  const one = (v: string) => v.replace(/^\/+/, '/')
  const m = folder.value?.movies.find((x) => one(x.filename) === one(want))
  if (m) openMovie.value = m
  void router.replace({ query: { ...route.query, open: undefined } })
}

let loadToken = 0
async function open(dir?: string) {
  const token = ++loadToken
  // The details belong to the folder they were opened in: leaving it (Back,
  // a link, a breadcrumb) closes them. A reload of the same folder keeps them (W47).
  if ((dir ?? folder.value?.root) !== folder.value?.dir) openMovie.value = null
  loading.value = true
  selection.clear()
  folderSelection.clear()
  folderMode.value = null
  bulk.value = null
  batchOpen.value = false
  coversOpen.value = false
  kodiOpen.value = false
  Object.keys(rowStates).forEach((k) => delete rowStates[k])
  try {
    const res = await api.media.folder(dir)
    if (token !== loadToken) return
    folder.value = res
    loadFailed.value = false
    openWanted()
  } catch {
    if (token === loadToken) loadFailed.value = true
  } finally {
    if (token === loadToken) loading.value = false
  }
}

function folderOf(p: string): string {
  const root = folder.value?.root ?? ''
  const dir = p.slice(0, p.lastIndexOf('/') + 1)
  const rel = root && dir.startsWith(root) ? dir.slice(root.length) : dir
  return t('media.inFolder', { folder: rel === '' ? t('media.rootFolder') : rel.replace(/\/$/, '') })
}

// --- row actions: rename, trash ------------------------------------------------

const rowStates = reactive<Record<string, RowState>>({})

async function previewRename(movie: Movie, newName: string, title?: string) {
  const key = movie.filename
  // Keep the suggestions: if the preview is refused, they're still there.
  const suggestions = rowStates[key]?.suggestions
  const sid = rowStates[key]?.sid
  rowStates[key] = { kind: 'rename', busy: true, suggestions, sid }
  // The answer is for this opening of the form: after Cancel (or Cancel and Rename again) it is dropped.
  const mine = () => rowStates[key]?.kind === 'rename' && rowStates[key]?.sid === sid
  try {
    const res = await api.media.renamePlan(movie.filename, newName, title)
    if (!mine()) return
    rowStates[key] = { kind: 'rename', plan: res.plan, busy: false, sid }
  } catch (err) {
    if (!mine()) return
    // a suggestion that arrived while the preview was asked for stays
    rowStates[key] = { kind: 'rename', busy: false, error: planErrorMessage(err), suggestions: rowStates[key]?.suggestions ?? suggestions, sid }
  }
}

// --- name suggestions (decision D2) ---------------------------------------------

// TMDB and the AI provider need their keys; until then their buttons are
// disabled with a hint. An admin asks the connector states once; everyone
// else (a family profile may manage recordings too) reads them from the
// menu's hub states: Recordings names a missing TMDB key, the AI Center a
// missing AI key, Plex its missing server.
const connectorSources = ref<{ sources: SuggestSources; plex: boolean } | null>(null)
const navItem = (id: string) => navigation.navigation?.sections.flatMap((x) => x.items).find((i) => i.id === id)
const notConfigured = (id: string) => (navItem(id)?.problems ?? []).some((p) => p.code === 'connector.notConfigured')
const suggestSources = computed<SuggestSources>(
  () =>
    connectorSources.value?.sources ?? {
      tmdb: !!navItem('media') && !(navItem('media')?.problems ?? []).some((p) => p.params?.connector === 'TMDB'),
      ai: !!navItem('discovery') && !notConfigured('discovery'),
    },
)
// A Plex server is connected: the batch rename may end with a library scan.
const plexConnected = computed(() => connectorSources.value?.plex ?? (!!navItem('plex') && !notConfigured('plex')))
// A Jellyfin or Emby server is set up: the same for it.
const jellyfinConnected = computed(() => !!navItem('jellyfin') && !notConfigured('jellyfin'))

// Every opening of a row's rename form gets its own number.
let renameSessions = 0
function startRename(movie: Movie) {
  rowStates[movie.filename] = { kind: 'rename', busy: false, sid: ++renameSessions }
}

async function suggest(movie: Movie, source: SuggestionSource) {
  const key = movie.filename
  const state = rowStates[key]
  if (!state) return
  rowStates[key] = { ...state, suggesting: source, suggestError: undefined }
  // The row may have been cancelled (or turned into another action) while the answer was on its way:
  // then it is not brought back as a half-empty state.
  const stillThere = () => rowStates[key]?.kind === state.kind && rowStates[key]?.sid === state.sid
  try {
    const res = await api.media.suggestName(movie.filename, source)
    if (!stillThere()) return
    rowStates[key] = { ...rowStates[key], suggesting: undefined, suggestions: res.suggestions }
  } catch (err) {
    if (!stillThere()) return
    rowStates[key] = { ...rowStates[key], suggesting: undefined, suggestions: undefined, suggestError: planErrorMessage(err) }
  }
}

async function previewTrash(movie: Movie) {
  const key = movie.filename
  rowStates[key] = { kind: 'trash', busy: true }
  try {
    const res = await api.media.trashPlan([movie.filename])
    rowStates[key] = { kind: 'trash', plan: res.plan, busy: false }
  } catch (err) {
    rowStates[key] = { kind: 'trash', busy: false, error: planErrorMessage(err) }
  }
}

async function confirmRow(movie: Movie) {
  const key = movie.filename
  const state = rowStates[key]
  if (!state?.plan) return
  rowStates[key] = { ...state, busy: true, error: undefined }
  try {
    await api.plans.apply(state.plan.id)
    notice.value = state.kind === 'rename' ? t('media.renamed', { title: movie.title }) : t('media.trashed', { title: movie.title })
    noticeTo.value = state.kind === 'rename' ? null : { notice: notice.value, tab: 'trash' }
    await open(folder.value?.dir)
  } catch (err) {
    // A failed or stale plan is used up; the user starts over.
    if (rowStates[key]?.sid !== state.sid) return // the form was closed or opened again meanwhile
    rowStates[key] = { kind: state.kind, busy: false, error: planErrorMessage(err), sid: state.sid }
  }
}

// --- one recording's details, and playing it on the TV ----------------------

const openMovie = ref<Movie | null>(null)
const playing = ref(false)
const played = ref(false)
const playError = ref('')
watch(openMovie, () => {
  playedOnBox.value = ''
  played.value = false
  playError.value = ''
})
// channel · date and time · length, leaving out what's unknown.
function movieSubtitle(m: Movie): string {
  const when = m.time > 0 ? formatMoment(m.time * 1000, 'dateTime', locale.value, timeZone.value) : ''
  return [m.serviceName, when, m.length ? t('media.detail.length', { length: m.length }) : ''].filter(Boolean).join(' · ')
}
// Other boxes this recording can play on (M7): a box with DreamHub on it
// that is on. Nothing is shown with one box.
const boxesStore = useBoxesStore()
const playedOnBox = ref('')
const playTargets = computed(() => boxesStore.others.filter((b) => b.online && (b.full || b.paired)))
async function playOnBox(m: Movie, target: string) {
  playing.value = true
  playError.value = ''
  try {
    await api.stream.playOn(target, m.filename, m.title)
    playedOnBox.value = boxesStore.boxes.find((b) => b.id === target)?.name ?? target
  } catch (err) {
    playError.value = planErrorMessage(err)
  } finally {
    playing.value = false
  }
}
// Where a recording stopped as a share of its length, for the browser player;
// the listed length is MM:SS. Unknown without it.
function resumeShare(m: Movie): number | undefined {
  const parts = m.length.split(':').map(Number)
  if (!m.resume || parts.length < 2 || parts.some((n) => !Number.isFinite(n))) return undefined
  const total = parts.length === 3 ? parts[0] * 3600 + parts[1] * 60 + parts[2] : parts[0] * 60 + parts[1]
  return total > 0 ? Math.min(0.99, m.resume / total) : undefined
}
// Playing is a zap to the recording's own reference — a live input like
// the remote (ControlHub), not a change to anything, so no preview.
async function playOnTv(m: Movie, startSec?: number) {
  playing.value = true
  playError.value = ''
  try {
    if (startSec) await api.media.playOnTv(m.filename, m.title, startSec)
    else await api.control.zap(m.serviceReference)
    played.value = true
  } catch (err) {
    playError.value = planErrorMessage(err)
  } finally {
    playing.value = false
  }
}

// --- bulk: move the selection to the trash ------------------------------------

const selection = reactive(new Set<string>())
function toggle(filename: string) {
  if (selection.has(filename)) selection.delete(filename)
  else if (selection.size >= MAX_SELECTION) notice.value = t('media.selectLimit', { max: MAX_SELECTION })
  else selection.add(filename)
}

// "Select all": every recording in this folder that file actions apply to.
// --- a big folder is drawn in steps --------------------------------------------
// Selection, row states and the open recording are keyed by file name outside
// the rows, so rows that are not drawn yet lose nothing.
const ROW_STEP = 150
const shownRows = ref(ROW_STEP)
// The order the person chose (newest or oldest first, title A–Z or Z–A), kept in this browser.
const sortBy = ref<RecordingSort>(loadRecordingSort())
watch(sortBy, saveRecordingSort)
const sortedMovies = computed(() => sortRecordings(folder.value?.movies ?? [], sortBy.value, locale.value))
const shownMovies = computed(() => sortedMovies.value.slice(0, shownRows.value))
const hiddenRows = computed(() => Math.max(0, (folder.value?.movies.length ?? 0) - shownRows.value))
watch(
  () => folder.value?.dir,
  () => {
    shownRows.value = ROW_STEP
  },
)
const showMoreRows = () => {
  shownRows.value += ROW_STEP
}
const showAllRows = () => {
  shownRows.value = folder.value?.movies.length ?? shownRows.value
}
let rowsObserver: IntersectionObserver | null = null
let moreEl: Element | null = null
function watchMore() {
  rowsObserver?.disconnect()
  rowsObserver = null
  if (!moreEl || typeof IntersectionObserver === 'undefined') return
  rowsObserver = new IntersectionObserver(
    (entries) => {
      if (entries.some((e) => e.isIntersecting)) showMoreRows()
    },
    { rootMargin: '800px 0px' },
  )
  rowsObserver.observe(moreEl)
}
function setMoreEl(el: unknown) {
  const next = el instanceof Element ? el : null
  if (next === moreEl) return
  moreEl = next
  watchMore()
}
// Observe again after each step: a sentinel that is still near the viewport asks for the next one.
watch(shownRows, () => void nextTick(watchMore))
onBeforeUnmount(() => rowsObserver?.disconnect())

const selectableCount = computed(() => folder.value?.movies.filter((m) => m.isRecording && !m.inUse).length ?? 0)
function selectAll() {
  const names = (folder.value?.movies ?? []).filter((m) => m.isRecording && !m.inUse).map((m) => m.filename)
  const { add, capped } = pickForSelectAll(names, selection)
  for (const f of add) selection.add(f)
  if (capped) notice.value = t('media.selectLimit', { max: MAX_SELECTION })
}

// --- bulk: rename the selection by the naming scheme ---------------------------
const batchOpen = ref(false)
function openBatch() {
  bulk.value = null
  moveOpen.value = false
  coversOpen.value = false
  kodiOpen.value = false
  batchOpen.value = true
}
async function onBatchDone(count: number, plexScan?: string, paths?: string[], jellyfinScan?: string) {
  batchOpen.value = false
  notice.value = t('media.batch.done', { n: count }, count)
  if (plexScan) notice.value += ' · ' + t(plexScan === 'done' ? 'media.batch.plexScanDone' : 'media.batch.plexScanFailed')
  if (jellyfinScan) notice.value += ' · ' + t(jellyfinScan === 'done' ? 'media.batch.jellyfinScanDone' : 'media.batch.jellyfinScanFailed')
  kodiOffer.value = { paths: paths ?? [], notice: notice.value }
  await open(folder.value?.dir)
  void loadUndo()
}

// --- move into another folder -----------
const moveOpen = ref(false)
const movePaths = ref<string[]>([])
// A link beside the notice to the folder the recordings went to.
const noticeDir = ref<{ notice: string; dir: string } | null>(null)
function openMove(paths: string[]) {
  bulk.value = null
  batchOpen.value = false
  coversOpen.value = false
  kodiOpen.value = false
  movePaths.value = paths
  moveOpen.value = true
}
async function onMoveDone(count: number, dir: string) {
  moveOpen.value = false
  selection.clear()
  notice.value = t('media.move.done', { n: count }, count)
  noticeDir.value = { notice: notice.value, dir }
  await open(folder.value?.dir)
  void loadUndo()
}

// --- folders: make, rename, delete -----
const folderSelection = reactive(new Set<string>())
const folderMode = ref<{ mode: 'create' | 'rename' | 'delete'; dirs: string[] } | null>(null)
function toggleFolder(p: string) {
  if (folderSelection.has(p)) folderSelection.delete(p)
  else folderSelection.add(p)
}
function openFolderMode(mode: 'create' | 'rename' | 'delete', dirs: string[]) {
  bulk.value = null
  batchOpen.value = false
  coversOpen.value = false
  kodiOpen.value = false
  moveOpen.value = false
  folderMode.value = { mode, dirs }
}
async function onFolderDone(mode: 'create' | 'rename' | 'delete', count: number) {
  folderMode.value = null
  folderSelection.clear()
  notice.value = t(`media.folders.${mode}.done`, { n: count }, count)
  await open(folder.value?.dir)
}

// --- undo of the latest batch rename (docs/RENAME_PLAN.md, R3) -----------------
const undoBatch = ref<UndoBatch | null>(null)
const undoOpen = ref(false)
async function loadUndo() {
  if (!can('recordings.manage')) return
  try {
    undoBatch.value = (await api.media.undoBatch()).batch
  } catch {
    undoBatch.value = null // the offer is a convenience; the change log has the moves
  }
}
async function onUndoDone(count: number) {
  undoOpen.value = false
  notice.value = t(undoBatch.value?.kind === 'move' ? 'media.undo.move.done' : 'media.undo.done', { n: count }, count)
  await open(folder.value?.dir)
  void loadUndo()
}

// --- bulk: save covers next to the selection ---------------------------------
const coversOpen = ref(false)
function openCovers() {
  bulk.value = null
  moveOpen.value = false
  batchOpen.value = false
  kodiOpen.value = false
  coversOpen.value = true
}
async function onCoversDone(count: number) {
  coversOpen.value = false
  notice.value = t('media.covers.done', { n: count }, count)
  await open(folder.value?.dir)
}

// --- bulk: Kodi's .nfo files and artwork (docs/RENAME_PLAN.md, R6) ---------------
// For the selection, or — offered with the notice — the recordings a batch
// rename just renamed (their new paths), while that notice is the one shown.
const kodiOpen = ref(false)
const kodiPaths = ref<string[]>([])
const kodiOffer = ref<{ paths: string[]; notice: string }>({ paths: [], notice: '' })
function openKodi(paths: string[]) {
  bulk.value = null
  batchOpen.value = false
  coversOpen.value = false
  moveOpen.value = false
  kodiPaths.value = paths
  kodiOffer.value = { paths: [], notice: '' }
  kodiOpen.value = true
}
async function onKodiDone(count: number) {
  kodiOpen.value = false
  notice.value = t('media.kodi.done', { n: count }, count)
  await open(folder.value?.dir)
}

const bulk = ref<{ plan?: Plan; busy: boolean; error?: string } | null>(null)

// The selection bar sits under the list, its previews above it: when one opens
// from the bar, bring it into view (a long list would leave it off the screen).
const previewsEl = ref<HTMLElement | null>(null)
watch(
  () => [batchOpen.value, coversOpen.value, kodiOpen.value, !!bulk.value],
  (now, before) => {
    if (now.some((open, i) => open && !before[i])) void nextTick(() => previewsEl.value?.scrollIntoView({ block: 'nearest', behavior: scrollBehavior() }))
  },
)
// The recordings the trash preview is about, by title: the rows that are
// checked may be above or below the preview.
const BULK_NAMES_SHOWN = 8
const bulkTrashNames = computed(() => {
  const titles = (folder.value?.movies ?? []).filter((m) => selection.has(m.filename)).map((m) => m.title)
  return { shown: titles.slice(0, BULK_NAMES_SHOWN), more: Math.max(0, titles.length - BULK_NAMES_SHOWN) }
})
async function previewBulkTrash() {
  moveOpen.value = false
  bulk.value = { busy: true }
  try {
    bulk.value = { plan: (await api.media.trashPlan([...selection])).plan, busy: false }
  } catch (err) {
    bulk.value = { busy: false, error: planErrorMessage(err) }
  }
}
async function confirmBulk() {
  const plan = bulk.value?.plan
  if (!plan) return
  bulk.value = { plan, busy: true }
  try {
    await api.plans.apply(plan.id)
    notice.value = t('media.bulkTrashed', { count: plan.changes.length }, plan.changes.length)
    noticeTo.value = { notice: notice.value, tab: 'trash' }
    await open(folder.value?.dir)
  } catch (err) {
    bulk.value = { busy: false, error: planErrorMessage(err) }
  }
}

// --- trash tab --------------------------------------------------------------------

const trash = ref<TrashItem[]>([])
const trashLoading = ref(false)
const trashError = ref('')
const trashTotal = computed(() => trash.value.reduce((sum, x) => sum + x.size, 0))
const trashAction = ref<TrashActionState | null>(null)

// Only the newest read of the trash may set rows, error and loading (W45).
let trashSeq = 0
async function loadTrash() {
  const mine = ++trashSeq
  trashLoading.value = true
  trashError.value = ''
  try {
    const items = (await api.media.trash()).items
    if (mine !== trashSeq) return
    trash.value = items
  } catch (err) {
    if (mine !== trashSeq) return
    trashError.value = planErrorMessage(err)
  } finally {
    if (mine === trashSeq) trashLoading.value = false
  }
}

async function previewTrashAction(kind: 'restore' | 'empty', paths: string[]) {
  const all = paths.length > 1
  trashAction.value = { kind, paths, all, busy: true }
  try {
    if (kind === 'restore') {
      const res = await api.media.restorePlan(paths)
      trashAction.value = { kind, paths, all, busy: false, plan: res.plan }
    } else {
      const res = await api.media.emptyPlan(paths)
      trashAction.value = { kind, paths, all, busy: false, plan: res.plan, bytes: res.bytes }
    }
  } catch (err) {
    trashAction.value = { kind, paths, all, busy: false, error: planErrorMessage(err) }
  }
}

async function confirmTrashAction() {
  const state = trashAction.value
  if (!state?.plan) return
  trashAction.value = { ...state, busy: true, error: undefined }
  try {
    await api.plans.apply(state.plan.id)
    notice.value = state.kind === 'restore' ? t('media.restored') : t('media.deleted', { count: state.paths.length }, state.paths.length)
    noticeTo.value = state.kind === 'restore' ? { notice: notice.value, tab: 'recordings' } : null
    trashAction.value = null
    await loadTrash()
  } catch (err) {
    trashAction.value = { ...state, busy: false, plan: undefined, error: planErrorMessage(err) }
  }
}

// ?dir= opens a folder directly — search results and custom tiles link a
// recording's folder this way. Opening a folder writes it there too, so the
// browser's Back goes up a folder (a phone's back button used to leave the
// page) and a reload stays in it; the root folder has no ?dir=.
const route = useRoute()
const router = useRouter()
const queryDir = () => (typeof route.query.dir === 'string' && route.query.dir ? route.query.dir : undefined)
watch(queryDir, (dir) => {
  if (route.name !== 'media') return // on the way out to another page
  // A folder link shows recordings, also from the trash tab (W46).
  if (activeTab.value !== 'recordings') switchTab('recordings')
  void open(dir)
})
// A link to a recording in the folder that is already shown (the same ?dir=)
// opens its details at once; with another folder the load does it (W46).
watch(
  () => route.query.open,
  (want) => {
    if (route.name !== 'media' || typeof want !== 'string' || !want) return
    if (activeTab.value !== 'recordings') switchTab('recordings')
    const shown = folder.value && (queryDir() ?? folder.value.root) === folder.value.dir
    if (shown && !loading.value) openWanted()
  },
)
function navigate(dir: string) {
  notice.value = '' // about the folder left behind
  const target = dir === folder.value?.root ? undefined : dir
  if (target === queryDir()) void open(dir)
  else void router.push({ query: { ...route.query, dir: target } })
}

onMounted(async () => {
  void open(queryDir())
  void loadUndo()
  // Only an admin may ask the connectors (a viewer would get a 403).
  const asking = can('settings.global') ? api.connectors() : Promise.reject(new Error('viewer'))
  asking
    .then((res) => {
      const ok = (id: string) => res.connectors.some((c) => c.id === id && c.state === 'ok')
      connectorSources.value = {
        sources: { tmdb: ok('tmdb'), ai: ok('openai') },
        // Set up counts even while the server is off: the plan then says why no scan is possible.
        plex: res.connectors.some((c) => c.id === 'plex' && (c.state === 'ok' || c.state === 'unreachable')),
      }
    })
    .catch(() => {
      // Not an admin, or unknown: the menu's hub states decide (suggestSources).
    })
  try {
    disks.value = (await api.media.disk()).disks
  } catch {
    // Disk usage is a bonus; the folder listing reports reachability.
  }
})
</script>

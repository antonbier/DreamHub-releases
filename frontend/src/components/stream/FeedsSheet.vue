<!--
  "On other devices" (docs/archive/PLAN_FEEDS.md, F4): the side sheet in Live TV that
  makes the box's channels and guide available to other players as an M3U and
  an XMLTV file. A feed is a saved choice (boxes, bouquets, options); its two
  addresses hold a random key, which is the credential — shown here only, to
  an administrator, and never logged. Creating or deleting a feed changes
  DreamHub's own data only, so it saves directly (no preview/apply); the
  "preview" below is what the feed holds, read from the cache.
-->
<template>
  <div ref="root" class="fixed inset-y-0 end-0 z-30 flex w-[34rem] max-w-full flex-col border-s border-line bg-side shadow-lg below-sm:w-full" role="dialog" :aria-label="t('feeds.title')" data-test="feeds-sheet">
    <div class="flex items-center gap-3 border-b border-line px-4 py-3">
      <h2 class="min-w-0 grow text-[16px] font-semibold text-text">{{ t('feeds.title') }}</h2>
      <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('feeds.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
    </div>

    <div class="grow overflow-y-auto p-4">
      <!-- The quick way: one channel to one player, no feed needed -->
      <section v-if="quick.length" class="mb-4 rounded-md border border-line bg-tile-2 p-4" data-test="feeds-quick">
        <h3 class="text-[14px] font-semibold text-text">{{ t('feeds.quick.title') }}</h3>
        <p class="mt-0.5 text-[12.5px] text-muted">{{ t('feeds.quick.lead') }}</p>
        <div v-for="q in quick" :key="q.kind" class="mt-3">
          <p class="text-[13px] text-text"><b>{{ t('feeds.quick.' + q.kind) }}</b> · {{ q.name }}</p>
          <div class="mt-1 flex items-center gap-2">
            <code class="min-w-0 grow break-all rounded-sm border border-line bg-field px-2 py-1.5 font-mono text-[12.5px] text-muted" :data-test="'feeds-quick-url-' + q.kind">{{ q.url }}</code>
            <button type="button" class="btn-secondary btn-sm shrink-0" :data-test="'feeds-quick-copy-' + q.kind" @click="copyQuick(q)">{{ copied === 'q-' + q.kind ? t('feeds.copied') : t('feeds.copy') }}</button>
            <button type="button" class="btn-secondary btn-sm shrink-0" :data-test="'feeds-quick-m3u-' + q.kind" @click="downloadPlaylist(q.url, q.name)">{{ t('feeds.quick.playlist') }}</button>
          </div>
        </div>
        <p class="mt-2 text-[12.5px] text-faint">{{ t('feeds.quick.note') }}</p>
      </section>
      <p class="text-[13px] text-muted">{{ t('feeds.intro') }}</p>
      <p v-if="loading" class="mt-3 text-[13.5px] text-muted" role="status">{{ t('common.loading') }}</p>
      <p v-else-if="loadFailed" class="mt-3 text-[13px] text-warn" role="alert"><ErrorText /></p>

      <!-- No feed yet -->
      <div v-else-if="!feeds.length && !editing" class="mt-4 flex flex-col items-start gap-2" data-test="feeds-empty">
        <p class="text-[14px] font-semibold text-text">{{ t('feeds.empty.title') }}</p>
        <p class="text-[13px] text-muted">{{ t('feeds.empty.body') }}</p>
        <!-- Which player? One tap makes the feed with sensible choices and shows that player's steps. -->
        <p class="mt-1 text-[13px] font-semibold text-muted">{{ t('feeds.empty.which') }}</p>
        <p class="text-[12.5px] text-faint" data-test="feeds-which-note">{{ t('feeds.empty.whichNote') }}</p>
        <div class="flex flex-wrap gap-2" role="group" :aria-label="t('feeds.empty.which')">
          <button v-for="p in QUICK_PLAYERS" :key="p" type="button" class="btn-secondary" :disabled="busy" :data-test="'feeds-quick-' + p" @click="quickStart(p)">{{ t('feeds.players.' + p) }}</button>
        </div>
        <p v-if="error" class="text-[12.5px] text-warn" role="alert" data-test="feeds-error">{{ error }}</p>
        <button type="button" class="mt-1 text-[13px] text-accent hover:underline" data-test="feeds-first" @click="startNew">{{ t('feeds.empty.create') }}</button>
      </div>

      <template v-else>
        <!-- Which feed -->
        <div class="mt-4 flex flex-wrap items-end gap-2">
          <label v-if="feeds.length" class="min-w-0 grow basis-48 text-[12.5px] text-faint">{{ t('feeds.feed') }}
            <select v-model="selectedId" class="mt-0.5 block w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13.5px] text-text" data-test="feeds-select" @change="pick">
              <option v-for="f in feeds" :key="f.id" :value="f.id">{{ f.name }}</option>
            </select>
          </label>
          <button type="button" class="btn-secondary btn-sm" data-test="feeds-new" @click="startNew">{{ t('feeds.new') }}</button>
        </div>

        <!-- Saved feed: the player's steps first, the feed's settings below -->
        <section v-if="feed && !editing" class="mt-4 rounded-md border border-line bg-tile-2 p-4" data-test="feeds-setup">
          <h3 ref="setupHeading" tabindex="-1" class="text-[16px] font-semibold text-text outline-none" data-test="feeds-setup-title">{{ t('feeds.setup.title', { player: t('feeds.players.' + player) }) }}</h3>
          <p class="mt-0.5 text-[13px] text-muted">{{ t('feeds.setup.lead') }}</p>
          <select v-model="player" class="mt-3 hidden w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13.5px] text-text below-sm:block" :aria-label="t('feeds.player')" data-test="feeds-player-select">
            <option v-for="p in FEED_PLAYERS" :key="p" :value="p">{{ t('feeds.players.' + p) }}</option>
          </select>
          <div class="mt-3 flex flex-wrap gap-1 rounded-sm bg-field p-1 below-sm:hidden" role="group" :aria-label="t('feeds.player')">
            <button v-for="p in FEED_PLAYERS" :key="p" type="button" class="rounded-sm px-3 py-1.5 text-[13px]" :class="player === p ? 'bg-accent font-semibold text-bg' : 'text-muted hover:bg-tile hover:text-text'" :aria-pressed="player === p" :data-test="'feeds-player-' + p" @click="player = p">{{ t('feeds.players.' + p) }}</button>
          </div>

          <ol class="mt-4 flex flex-col gap-2.5" data-test="feeds-guide">
            <li v-for="n in guideSteps" :key="n" class="flex gap-3 text-[13.5px] text-text">
              <span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-accent text-[12px] font-semibold text-bg" aria-hidden="true">{{ n }}</span>
              <span class="pt-0.5">{{ t(`feeds.guide.${player}.${n}`) }}</span>
            </li>
          </ol>

          <h4 class="mt-4 text-[12.5px] font-semibold text-muted">{{ t('feeds.setup.addresses') }}</h4>
          <div class="mt-1.5 flex flex-col gap-2">
            <div v-for="u in urls" :key="u.file" class="flex items-center gap-2">
              <span v-if="u.label" class="w-24 shrink-0 text-[12.5px] text-muted">{{ u.label }}</span>
              <code class="min-w-0 grow truncate rounded-sm border border-line bg-field px-2 py-1.5 font-mono text-[12.5px] text-muted" :title="t('feeds.secret')" :data-test="'feeds-url-' + u.file">{{ hideKey(u.url, feed.key) }}</code>
              <button type="button" class="btn-secondary btn-sm shrink-0" :disabled="!status?.ready" :data-test="'feeds-copy-' + u.file" @click="copy(u)">{{ copied === u.file ? t('feeds.copied') : t('feeds.copy') }}</button>
            </div>
            <p v-if="copyFailed" class="text-[12.5px] text-warn" role="alert">{{ t('feeds.copyFailed') }}</p>
          </div>
          <p class="mt-2 text-[12.5px] text-faint">{{ t('feeds.secretNote') }}</p>
          <p v-if="player === 'xtream'" class="mt-1 text-[12.5px] text-faint" data-test="feeds-xtream-note">{{ t('feeds.xtream.note') }}</p>
          <p v-if="tunerRows && feed.tunerPort && portOpen" class="mt-1 text-[12.5px] text-warn" data-test="feeds-port-warn">{{ t('feeds.tuner.openWarn') }}</p>
          <div v-if="tunerRows && !feed.tunerPort" class="mt-2 flex flex-wrap items-center gap-2 text-[12.5px] text-muted" data-test="feeds-useport">
            <span>{{ t('feeds.tuner.noPathHint') }}</span>
            <button type="button" class="btn-secondary btn-sm" :disabled="busy" data-test="feeds-useport-btn" @click="useOwnPort">{{ t('feeds.tuner.useOwnPort') }}</button>
          </div>
          <p v-if="error" class="mt-1 text-[12.5px] text-warn" role="alert">{{ error }}</p>
          <details v-if="tunerRows" class="mt-3 text-[12.5px] text-faint" data-test="feeds-trouble">
            <summary class="cursor-pointer text-muted">{{ t('feeds.trouble.title') }}</summary>
            <p class="mt-1">{{ t('feeds.trouble.port') }}</p>
            <p class="mt-1">{{ t('feeds.trouble.threadfin') }}</p>
            <p class="mt-1" data-test="feeds-tuner-note">{{ t('feeds.tuner.note', { n: feed.maxStreams || 2 }) }}</p>
          </details>

          <div class="mt-4 rounded-sm border bg-tile p-3" :class="needsAttention ? 'border-warn' : 'border-line'" data-test="feeds-preview">
            <template v-if="status && status.ready">
              <p class="text-[13.5px] text-text"><b>{{ t('feeds.preview.channels', { n: number(status.channels) }, status.channels) }}</b>
                <template v-if="status.radio"> ({{ t('feeds.preview.radio', { n: number(status.radio) }, status.radio) }})</template>
                · {{ t('feeds.preview.noGuide', { n: number(status.withoutGuide) }, status.withoutGuide) }}
                <template v-if="status.skipped"> · {{ t('feeds.preview.skipped', { n: number(status.skipped) }, status.skipped) }}</template></p>
              <p v-if="feed.recordings && player === 'xtream'" class="mt-1 text-[12.5px] text-muted" data-test="feeds-recordings-count">
                {{ t('feeds.preview.recordings', { n: number(status.recordings) }, status.recordings) }}<template v-if="status.series"> ({{ t('feeds.preview.series', { n: number(status.series) }, status.series) }})</template>
              </p>
              <p v-for="b in status.boxes.filter((x) => x.missing?.length)" :key="b.box" class="mt-1 text-[12.5px] text-warn" data-test="feeds-missing">
                {{ t('feeds.preview.missing', { box: b.name, n: number(b.missing?.length ?? 0) }, b.missing?.length ?? 0) }}
                <template v-if="b.at">{{ ' ' }}{{ t('feeds.preview.lastCopy', { when: ago(b.at) }) }}</template>
              </p>
              <p v-for="b in status.boxes.filter((x) => !x.online && x.ready)" :key="'off-' + b.box" class="mt-1 text-[12.5px] text-muted">{{ t('feeds.preview.offline', { box: b.name }) }}</p>
              <p v-if="feed.tunerPort && tunerPortProblem" class="mt-1 text-[12.5px] text-warn" data-test="feeds-tunerport-problem">{{ t('feeds.preview.tunerPort.' + tunerPortProblem, { port: status.tunerPort?.port ?? 0 }) }}</p>
              <template v-if="feed.wake && feed.streamVia !== 'box'">
                <p v-for="b in status.boxes.filter((x) => !x.wake)" :key="'wake-' + b.box" class="mt-1 text-[12.5px] text-muted" data-test="feeds-nowake">{{ t('feeds.preview.noWake', { box: b.name }) }}</p>
              </template>
            </template>
            <template v-else>
              <p class="text-[13.5px] text-text" role="status" data-test="feeds-preparing"><b>{{ t('feeds.preview.preparing') }}</b>
                <template v-if="waitingFor">{{ ' ' }}{{ t('feeds.preview.reading', { box: waitingFor }) }}</template></p>
              <p class="mt-1 text-[12.5px] text-muted">{{ t('feeds.preview.background') }}</p>
            </template>
          </div>

          <div class="mt-4 flex items-center gap-2 text-[13px]" data-test="feeds-lastfetch" role="status">
            <span class="h-2 w-2 shrink-0 rounded-full" :class="tunerRows && !fetchedNow ? 'animate-pulse bg-faint' : lastFetch ? (needsAttention ? 'bg-warn' : 'bg-ok') : 'bg-faint'" />
            <span class="text-muted">{{ lastFetchText }}</span>
          </div>
        </section>
        <!-- The feed's own settings: folded once it is saved -->
        <details class="mt-4 rounded-md border border-line" :open="settingsOpen" data-test="feeds-settings" @toggle="settingsOpen = ($event.target as HTMLDetailsElement).open">
          <summary class="cursor-pointer px-4 py-2.5 text-[13.5px] font-semibold text-text">{{ t('feeds.settingsTitle') }}</summary>
          <div class="px-4 pb-4">
        <!-- What should be in it -->
        <form class="flex flex-col gap-3" data-test="feeds-form" @submit.prevent="save">
          <h3 class="text-[13px] font-semibold text-muted">{{ t('feeds.what') }}</h3>
          <label class="text-[12.5px] text-faint">{{ t('feeds.name') }}
            <input v-model="draft.name" type="text" maxlength="80" required class="mt-0.5 block w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13.5px] text-text" data-test="feeds-name" />
          </label>

          <fieldset v-for="b in boxChoices" :key="b.id" class="rounded-sm border border-line bg-tile-2 p-3">
            <legend class="sr-only">{{ b.name }}</legend>
            <label class="flex items-center gap-2 text-[14px] font-semibold text-text">
              <input v-model="draft.boxes[b.id].on" type="checkbox" :data-test="'feeds-box-' + b.id" @change="loadBouquets(b.id)" />{{ b.name }}
            </label>
            <template v-if="draft.boxes[b.id].on">
              <label class="mt-2 flex items-center gap-2 text-[13px] text-muted">
                <input v-model="draft.boxes[b.id].all" type="checkbox" :data-test="'feeds-all-' + b.id" />{{ t('feeds.allBouquets') }}
              </label>
              <div v-if="!draft.boxes[b.id].all" class="mt-2 flex flex-wrap gap-2" role="group" :aria-label="t('feeds.bouquetsOf', { box: b.name })">
                <p v-if="bouquetErrors[b.id]" class="text-[12.5px] text-warn" role="alert">{{ t('feeds.bouquetsFailed') }}</p>
                <button
                  v-for="q in bouquetsOf[b.id] ?? []"
                  :key="q.serviceReference"
                  type="button"
                  class="rounded-full border px-3 py-1 text-[13px]"
                  :class="draft.boxes[b.id].refs.includes(q.serviceReference) ? 'border-accent text-text' : 'border-line text-muted'"
                  :aria-pressed="draft.boxes[b.id].refs.includes(q.serviceReference)"
                  @click="toggleRef(b.id, q.serviceReference)"
                >{{ q.serviceName }}</button>
                <template v-if="draft.radio">
                  <p v-if="radioErrors[b.id]" class="text-[12.5px] text-warn" role="alert">{{ t('feeds.radioFailed') }}</p>
                  <button
                    v-for="q in radioOf[b.id] ?? []"
                    :key="q.serviceReference"
                    type="button"
                    class="rounded-full border px-3 py-1 text-[13px]"
                    :class="draft.boxes[b.id].refs.includes(q.serviceReference) ? 'border-accent text-text' : 'border-line text-muted'"
                    :aria-pressed="draft.boxes[b.id].refs.includes(q.serviceReference)"
                    :data-test="'feeds-radio-' + b.id"
                    @click="toggleRef(b.id, q.serviceReference)"
                  ><Icon name="radio" :size="14" class="me-1 inline align-[-2px]" />{{ q.serviceName || t('feeds.allRadio') }}</button>
                </template>
              </div>
            </template>
          </fieldset>

          <details class="text-[13px]" :open="moreOpen">
            <summary class="cursor-pointer text-muted">{{ t('feeds.more') }}</summary>
          <div class="mt-2 flex flex-col gap-3">
          <label class="flex items-center gap-2 text-[13px] text-muted">
            <input v-model="draft.radio" type="checkbox" data-test="feeds-radio" @change="loadAllRadio" />{{ t('feeds.radio') }}
          </label>
          <p class="-mt-2 text-[12.5px] text-faint">{{ t('feeds.radioHint') }}</p>
          <label class="flex items-center gap-2 text-[13px] text-muted">
            <input v-model="draft.recordings" type="checkbox" data-test="feeds-recordings" />{{ t('feeds.recordings') }}
          </label>
          <p class="-mt-2 text-[12.5px] text-faint">{{ t('feeds.recordingsHint') }}</p>

          <!-- Addresses -->
          <h3 class="mt-1 text-[13px] font-semibold text-muted">{{ t('feeds.addresses') }}</h3>
          <label class="text-[12.5px] text-faint">{{ t('feeds.addressIn') }}
            <select v-model="draft.addressMode" class="mt-0.5 block w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13.5px] text-text" data-test="feeds-mode">
              <option value="auto">{{ t('feeds.mode.auto', { host: pageHost }) }}</option>
              <option v-if="lanAddress" value="lan">{{ t('feeds.mode.lan', { host: lanAddress }) }}</option>
              <option value="own">{{ t('feeds.mode.own') }}</option>
            </select>
          </label>
          <template v-if="draft.addressMode === 'own'">
            <input v-model="draft.address" type="text" :aria-label="t('feeds.ownAddress')" :placeholder="t('feeds.ownPlaceholder')" class="rounded-sm border border-line bg-field px-2 py-1.5 text-[13.5px] text-text" data-test="feeds-own" />
            <p v-if="ownNeedsAllowing" class="text-[12.5px] text-warn" role="alert" data-test="feeds-hostwarn">
              {{ t('feeds.hostNotAllowed', { host: ownHost }) }}
              <RouterLink to="/settings/access" class="text-accent hover:underline">{{ t('feeds.openSettings') }}</RouterLink>
            </p>
          </template>
          <p class="text-[12.5px] text-faint">{{ t('feeds.fixedAddress') }}</p>

          </div>
            <div class="mt-2 flex flex-col gap-3">
              <label class="flex items-center gap-3 text-[13px] text-muted"><span class="grow">{{ t('feeds.maxStreams') }}</span>
                <input v-model.number="draft.maxStreams" type="number" min="0" max="16" class="w-20 rounded-sm border border-line bg-field px-2 py-1 text-[13.5px] text-text" data-test="feeds-max" />
              </label>
              <p class="-mt-2 text-[12.5px] text-faint">{{ t('feeds.maxStreamsHint') }}</p>
              <label class="flex items-center gap-3 text-[13px] text-muted"><span class="grow">{{ t('feeds.days') }}</span>
                <select v-model.number="draft.guideDays" class="rounded-sm border border-line bg-field px-2 py-1 text-[13.5px] text-text" data-test="feeds-days">
                  <option :value="1">{{ t('feeds.dayCount', { n: 1 }, 1) }}</option>
                  <option :value="3">{{ t('feeds.dayCount', { n: 3 }, 3) }}</option>
                  <option :value="7">{{ t('feeds.dayCount', { n: 7 }, 7) }}</option>
                </select>
              </label>
              <label v-for="b in activeBoxes" :key="'sa-' + b.id" class="flex items-center gap-3 text-[13px] text-muted"><span class="grow">{{ t('feeds.streamAddress', { box: b.name }) }}</span>
                <input v-model="draft.boxes[b.id].streamAddress" type="text" :placeholder="t('feeds.streamAddressAuto')" class="w-44 rounded-sm border border-line bg-field px-2 py-1 text-[13.5px] text-text" />
              </label>
              <p class="-mt-2 text-[12.5px] text-faint">{{ t('feeds.streamAddressHint') }}</p>
              <label class="flex items-center gap-3 text-[13px] text-muted"><span class="grow">{{ t('feeds.streamVia') }}</span>
                <select v-model="draft.streamVia" class="rounded-sm border border-line bg-field px-2 py-1 text-[13.5px] text-text" data-test="feeds-via">
                  <option value="box">{{ t('feeds.via.box') }}</option>
                  <option value="redirect">{{ t('feeds.via.redirect') }}</option>
                  <option value="relay">{{ t('feeds.via.relay') }}</option>
                </select>
              </label>
              <p class="-mt-2 text-[12.5px] text-faint">{{ t('feeds.viaHint.' + draft.streamVia) }}</p>
              <template v-if="draft.streamVia !== 'box'">
                <label class="flex items-center gap-2 text-[13px] text-muted"><input v-model="draft.wake" type="checkbox" data-test="feeds-wake" />{{ t('feeds.wake') }}</label>
                <p class="-mt-2 text-[12.5px] text-faint">{{ t('feeds.wakeHint') }}</p>
              </template>
              <label class="flex items-center gap-2 text-[13px] text-muted"><input v-model="draft.tunerPort" type="checkbox" data-test="feeds-tunerport" />{{ t('feeds.tunerPort') }}</label>
              <p class="-mt-2 text-[12.5px]" :class="draft.tunerPort ? 'text-warn' : 'text-faint'" data-test="feeds-tunerport-hint">{{ t('feeds.tunerPortHint') }}</p>
              <label class="flex items-center gap-2 text-[13px] text-muted"><input v-model="draft.enrich" type="checkbox" />{{ t('feeds.enrich') }}</label>
              <p class="-mt-2 text-[12.5px] text-faint">{{ t('feeds.enrichHint') }}</p>
            </div>
          </details>

          <p v-if="error" class="text-[12.5px] text-warn" role="alert" data-test="feeds-error">{{ error }}</p>
          <div class="flex flex-wrap items-center gap-2">
            <button type="submit" class="btn-primary" :disabled="busy || !canSave" data-test="feeds-save">{{ editing === 'new' ? t('feeds.create') : t('feeds.save') }}</button>
            <button v-if="editing === 'new' && feeds.length" type="button" class="btn-secondary" @click="cancelNew">{{ t('feeds.cancel') }}</button>
          </div>
        </form>
          </div>
        </details>
        <template v-if="feed && !editing">
          <details class="mt-4 rounded-md border border-line" data-test="feeds-good">
            <summary class="cursor-pointer px-4 py-2.5 text-[13.5px] font-semibold text-text">{{ t('feeds.goodToKnow') }}</summary>
            <div class="px-4 pb-4">
          <p class="mt-1 text-[12.5px] text-faint">{{ t('feeds.tuners') }}</p>
          <p class="mt-1 text-[12.5px] text-faint">{{ feed.streamVia === 'relay' ? t('feeds.boxLoginRelay') : t('feeds.boxLogin') }}</p>
          <p class="mt-1 text-[12.5px] text-faint">{{ t('feeds.bandwidth') }}</p>

          <div class="mt-4 flex items-center gap-3">
            <QrImage :text="origin" :alt="t('feeds.qrAlt')" />
            <div class="min-w-0 text-[13px]"><b class="text-text">{{ t('feeds.phone') }}</b><p class="text-muted">{{ t('feeds.phoneNote') }}</p></div>
          </div>

            </div>
          </details>
          <div class="mt-5 border-t border-line-soft pt-3">
            <template v-if="confirmDelete">
              <p class="text-[13px] text-text">{{ t('feeds.deleteAsk', { name: feed.name }) }}</p>
              <div class="mt-2 flex gap-2">
                <button type="button" class="btn-secondary btn-sm" @click="confirmDelete = false">{{ t('feeds.cancel') }}</button>
                <button type="button" class="btn-primary btn-sm" :disabled="busy" data-test="feeds-delete-confirm" @click="remove">{{ t('feeds.delete') }}</button>
              </div>
            </template>
            <button v-else type="button" class="text-[12.5px] text-muted hover:text-text" data-test="feeds-delete" @click="confirmDelete = true">{{ t('feeds.deleteFeed') }}</button>
          </div>
        </template>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { api, ApiError } from '@/api/client'
import Icon from '@/components/Icon.vue'
import ErrorText from '@/components/ErrorText.vue'
import QrImage from '@/components/extensions/QrImage.vue'
import { useBoxesStore } from '@/stores/boxes'
import { useFocusTrap } from '@/composables/useFocusTrap'
import { copyText } from '@/lib/clipboard'
import { downloadPlaylist } from '@/lib/externalPlayer'
import { formatAgo } from '@/lib/format'
import { FEED_PLAYERS, TUNER_PLAYERS, feedUrl, guideStepCount, hideKey, hostNeedsAllowing, hostOf, tunerPortUrl, tunerUrl, xtreamLogin, type FeedPlayer } from '@/lib/feedAddress'
import type { Bouquet, StreamFeed, StreamFeedInput, StreamFeedStatus } from '@/api/types'

withDefaults(defineProps<{ quick?: { kind: 'here' | 'tv'; name: string; url: string }[] }>(), { quick: () => [] })
const emit = defineEmits<{ close: [] }>()
const { t, locale } = useI18n()
const boxStore = useBoxesStore()
const root = ref<HTMLElement | null>(null)
const closeEl = ref<HTMLButtonElement | null>(null)
const setupHeading = ref<HTMLElement | null>(null)
useFocusTrap(root, { onEscape: () => emit('close') })
// Where the focus was when the sheet opened (the button or link that opened it):
// it goes back there on close, so a keyboard user is not left at the page's top.
const opener = document.activeElement instanceof HTMLElement && document.activeElement !== document.body ? document.activeElement : null

const origin = window.location.origin
const pageHost = window.location.host
const number = (n: number) => new Intl.NumberFormat(locale.value).format(n)
const ago = (at: string) => formatAgo(at, locale.value)

const loading = ref(true)
const loadFailed = ref(false)
const feeds = ref<StreamFeed[]>([])
const selectedId = ref<number | null>(null)
const editing = ref<'' | 'new'>('')
const busy = ref(false)
// The feed's settings are folded once a feed exists; a new feed starts with them open.
const settingsOpen = ref(true)
const error = ref('')
const status = ref<StreamFeedStatus | null>(null)
const player = ref<FeedPlayer>('tivimate')
// Each feed remembers the player it was made for, in this browser.
const playerKey = (id: number) => `dreamhub.feeds.player.${id}`
function rememberedPlayer(id: number | null): FeedPlayer | null {
  if (id === null) return null
  try {
    const v = localStorage.getItem(playerKey(id)) as FeedPlayer | null
    return v && (FEED_PLAYERS as readonly string[]).includes(v) ? v : null
  } catch { return null }
}
// A feed seen in another browser has no remembered player: the one it is named
// after, or the one that read it last, is the likeliest.
function guessPlayer(f: StreamFeed | null): FeedPlayer | null {
  if (!f) return null
  const name = f.name.toLowerCase()
  const byName = FEED_PLAYERS.filter((p) => p !== 'channels').find((p) => name.includes(p) || name.includes(t('feeds.players.' + p).toLowerCase()))
  if (byName) return byName
  const agent = [f.lastFetch?.playlist?.agent, f.lastFetch?.epg?.agent].join(' ').toLowerCase()
  return FEED_PLAYERS.find((p) => agent.includes(p)) ?? null
}
const copied = ref('')
const copyFailed = ref(false)
const confirmDelete = ref(false)
const allowedHosts = ref<string[]>([])
const lanAddress = ref('')
const bouquetsOf = reactive<Record<string, Bouquet[]>>({})
const bouquetErrors = reactive<Record<string, boolean>>({})
const radioOf = reactive<Record<string, Bouquet[]>>({})
const radioErrors = reactive<Record<string, boolean>>({})

interface BoxDraft { on: boolean; all: boolean; refs: string[]; streamAddress: string }
const draft = reactive({
  name: '',
  boxes: {} as Record<string, BoxDraft>,
  addressMode: 'auto' as StreamFeed['addressMode'],
  address: '',
  guideDays: 3 as 1 | 3 | 7,
  maxStreams: 0,
  enrich: false,
  streamVia: 'box' as StreamFeed['streamVia'],
  radio: false,
  wake: false,
  recordings: false,
  tunerPort: false,
})

const boxChoices = computed(() => boxStore.boxes.filter((b) => b.allowed))
const activeBoxes = computed(() => boxChoices.value.filter((b) => draft.boxes[b.id]?.on))
const feed = computed(() => feeds.value.find((f) => f.id === selectedId.value) ?? null)
const ownHost = computed(() => (draft.addressMode === 'own' ? hostOf(draft.address) : ''))
const ownNeedsAllowing = computed(() => hostNeedsAllowing(ownHost.value, allowedHosts.value))
const canSave = computed(() => draft.name.trim() !== '' && activeBoxes.value.length > 0 && (draft.addressMode !== 'own' || draft.address.trim() !== ''))

watch(player, (p) => {
  if (selectedId.value === null) return
  try { localStorage.setItem(playerKey(selectedId.value), p) } catch { /* not remembered */ }
})
watch(() => draft.addressMode, (mode) => {
  if (mode === 'lan' && !draft.address.trim()) draft.address = lanAddress.value
})

function blankBox(): BoxDraft { return { on: false, all: true, refs: [], streamAddress: '' } }

// The extras (radio, recordings, addresses) stay folded for a new feed unless
// the feed already uses one: most people only name it and pick channels.
const moreOpen = ref(false)

function fill(f: StreamFeed | null) {
  draft.name = f?.name ?? ''
  // A page opened through a reverse proxy (a name, not an address) would put
  // the proxy's name into the feed; a media server in the home network wants
  // this machine's own address, so a new feed starts with that when it is known.
  const proxied = !f && !!lanAddress.value && !/^[\d.]+$|^\[/.test(pageHost.replace(/:\d+$/, ''))
  draft.addressMode = f?.addressMode ?? (proxied ? 'lan' : 'auto')
  draft.address = f?.address ?? (proxied ? lanAddress.value : '')
  draft.guideDays = f?.guideDays ?? 3
  moreOpen.value = !!f && (f.addressMode !== 'auto' || f.radio || f.recordings)
  draft.maxStreams = f?.maxStreams ?? 0
  draft.enrich = f?.enrich ?? false
  draft.streamVia = f?.streamVia ?? 'box'
  draft.radio = f?.radio ?? false
  draft.wake = f?.wake ?? false
  draft.recordings = f?.recordings ?? false
  draft.tunerPort = f?.tunerPort ?? false
  const first = boxChoices.value[0]?.id
  for (const b of boxChoices.value) {
    const fb = f?.boxes.find((x) => x.box === b.id)
    draft.boxes[b.id] = fb
      ? { on: true, all: fb.bouquets.length === 0, refs: [...fb.bouquets], streamAddress: fb.streamAddress ?? '' }
      : { ...blankBox(), on: !f && b.id === first }
    if (draft.boxes[b.id].on) void loadBouquets(b.id)
  }
}

async function loadBouquets(id: string) {
  if (!draft.boxes[id]?.on || bouquetsOf[id]) return
  void loadRadio(id)
  try {
    bouquetsOf[id] = (await api.stream.feeds.bouquetsOf(id)).bouquets
    bouquetErrors[id] = false
  } catch {
    bouquetErrors[id] = true
  }
}

// The radio bouquets are read only once the feed carries radio.
async function loadRadio(id: string) {
  if (!draft.radio || !draft.boxes[id]?.on || radioOf[id]) return
  try {
    radioOf[id] = (await api.stream.feeds.radioBouquetsOf(id)).bouquets
    radioErrors[id] = false
  } catch {
    radioErrors[id] = true
  }
}
function loadAllRadio() {
  for (const b of activeBoxes.value) void loadRadio(b.id)
}

function toggleRef(box: string, ref: string) {
  const d = draft.boxes[box]
  d.refs = d.refs.includes(ref) ? d.refs.filter((r) => r !== ref) : [...d.refs, ref]
}

function pick() {
  confirmDelete.value = false
  baselineAt.value = null
  player.value = rememberedPlayer(selectedId.value) ?? guessPlayer(feed.value) ?? player.value
  fill(feed.value)
  void poll()
}
function startNew() {
  settingsOpen.value = true
  editing.value = 'new'
  selectedId.value = null
  status.value = null
  error.value = ''
  fill(null)
}
// The players a first feed is drafted for with one tap: the form opens with every
// bouquet of the box, the page's own address (or this machine's, behind a proxy), the
// player's name and, for a media server, its own port. Nothing is saved until the person
// presses Create (F-080); the sheet then shows that player's steps.
const OWN_PORT_PLAYERS: FeedPlayer[] = ['plex', 'jellyfin', 'emby']
const QUICK_PLAYERS: FeedPlayer[] = ['tivimate', 'kodi', 'vlc', 'plex', 'jellyfin', 'emby']
async function quickStart(p: FeedPlayer) {
  startNew()
  player.value = p
  draft.name = t('feeds.players.' + p)
  // A media server wants a bare address: its tuner goes on the feed's own port from the start.
  if (OWN_PORT_PLAYERS.includes(p)) draft.tunerPort = true
  // The draft is shown, not saved: the form names the boxes, bouquets and port it proposes.
  void nextTick(() => document.querySelector<HTMLInputElement>('[data-test="feeds-name"]')?.focus())
}
function cancelNew() {
  editing.value = ''
  settingsOpen.value = false
  selectedId.value = feeds.value[0]?.id ?? null
  pick()
}

function input(): StreamFeedInput {
  return {
    name: draft.name.trim(),
    addressMode: draft.addressMode,
    address: draft.addressMode === 'auto' ? '' : draft.address.trim(),
    boxes: activeBoxes.value.map((b) => {
      const d = draft.boxes[b.id]
      return { box: b.id, bouquets: d.all ? [] : d.refs, ...(d.streamAddress.trim() ? { streamAddress: d.streamAddress.trim() } : {}) }
    }),
    guideDays: draft.guideDays,
    maxStreams: draft.maxStreams || 0,
    enrich: draft.enrich,
    streamVia: draft.streamVia,
    radio: draft.radio,
    wake: draft.wake,
    recordings: draft.recordings,
    tunerPort: draft.tunerPort,
  }
}

async function save() {
  busy.value = true
  error.value = ''
  try {
    const saved = editing.value === 'new' ? await api.stream.feeds.create(input()) : await api.stream.feeds.change(feed.value!.id, input())
    feeds.value = editing.value === 'new' ? [...feeds.value, saved] : feeds.value.map((f) => (f.id === saved.id ? saved : f))
    editing.value = ''
    settingsOpen.value = false
    selectedId.value = saved.id
    try { localStorage.setItem(playerKey(saved.id), player.value) } catch { /* not remembered */ }
    status.value = null
    void poll()
    // The button that was pressed (a player in the empty state, a form) is gone: the focus goes to the set-up.
    void nextTick(() => setupHeading.value?.focus())
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'invalid_feed' ? e.message : t('feeds.saveFailed')
  } finally {
    busy.value = false
  }
}

// A server that refuses an address with a path: the tuner moves to the feed's own port.
async function useOwnPort() {
  draft.tunerPort = true
  await save()
  if (error.value) draft.tunerPort = false // refused (another feed holds the port): the form must not keep the tick
}

async function remove() {
  if (!feed.value) return
  busy.value = true
  try {
    await api.stream.feeds.remove(feed.value.id)
    feeds.value = feeds.value.filter((f) => f.id !== selectedId.value)
    confirmDelete.value = false
    selectedId.value = feeds.value[0]?.id ?? null
    status.value = null
    if (selectedId.value !== null) pick()
  } catch {
    error.value = t('feeds.saveFailed')
  } finally {
    busy.value = false
  }
}

// --- the preview and the check ------------------------------------------------

let timer: ReturnType<typeof setTimeout> | undefined
let alive = true
async function poll() {
  clearTimeout(timer)
  const f = feed.value
  if (!f || editing.value) return
  try {
    const s = await api.stream.feeds.status(f.id)
    if (f.id !== selectedId.value) return
    status.value = s
    // Reads by players show up in the list.
    if (baselineAt.value === null) baselineAt.value = lastFetch.value?.at ?? ''
    const list = await api.stream.feeds.list()
    feeds.value = list.feeds
  } catch {
    /* the preview stays as it was */
  }
  // Fast while the first build runs, slow afterwards (the last fetch moves).
  if (alive) timer = setTimeout(poll, status.value?.ready ? (tunerRows.value && !fetchedNow.value ? 5000 : 20000) : 3000)
}

const waitingFor = computed(() => status.value?.boxes.find((b) => !b.ready)?.name ?? '')
const needsAttention = computed(() => !!status.value?.boxes.some((b) => b.missing?.length))

const lastFetch = computed(() => {
  const l = feed.value?.lastFetch
  const fetches = [l?.playlist, l?.epg].filter((x) => x?.at) as { at: string; agent?: string }[]
  fetches.sort((a, b) => b.at.localeCompare(a.at))
  return fetches[0] ?? null
})
// The set-up check for a tuner player: a read since this sheet opened means the
// server found the tuner. (The tuner's channel list counts as a playlist read.)
// "Since" is the last read when the sheet (or the feed) was opened, not a clock
// comparison: the box's clock and the browser's need not agree.
const baselineAt = ref<string | null>(null)
const fetchedNow = computed(() => baselineAt.value !== null && !!lastFetch.value && lastFetch.value.at !== baselineAt.value)
const portOpen = computed(() => !!status.value?.tunerPort?.listening)
const lastFetchText = computed(() => {
  const l = lastFetch.value
  if (tunerRows.value) {
    const who = playerName.value
    if (fetchedNow.value) return t('feeds.check.found', { player: productOf(l?.agent) || who, n: number(status.value?.channels ?? 0) }, status.value?.channels ?? 0)
    return t('feeds.check.waiting', { player: who }) + (l ? ' ' + t('feeds.check.last', { when: ago(l.at), player: l.agent || t('feeds.check.unknownPlayer') }) : '')
  }
  if (!l) return status.value?.ready ? t('feeds.check.never') : t('feeds.check.notYet')
  return t('feeds.check.last', { when: ago(l.at), player: l.agent || t('feeds.check.unknownPlayer') })
})

// The tuner address(es) of a network tuner (X6): under the feed's door, and
// the feed's own port when it holds it and the port is open.
// "PlexMediaServer/1.43.4.10903-e5521bd8c (Linux)" -> "PlexMediaServer"
const productOf = (agent?: string) => (agent ?? '').split(/[\/\s]/)[0]
const playerName = computed(() => t('feeds.players.' + player.value))
const tunerRows = computed(() => TUNER_PLAYERS.includes(player.value) || player.value === 'jellyfin')
const tunerPortProblem = computed(() => {
  if (!feed.value?.tunerPort || !status.value) return ''
  const p = status.value.tunerPort
  if (!p) return 'off'
  return p.failed ? 'failed' : p.listening ? '' : 'starting'
})

const urls = computed<{ file: string; url: string; label?: string }[]>(() => {
  const f = feed.value
  if (!f) return []
  if (player.value === 'xtream') {
    const l = xtreamLogin(f, origin)
    return (['server', 'user', 'password'] as const).map((file) => ({ file, url: l[file], label: t('feeds.xtream.' + file) }))
  }
  const epg = { file: 'epg.xml', url: feedUrl(f, 'epg.xml', origin) }
  const playlist = { file: 'playlist.m3u', url: feedUrl(f, 'playlist.m3u', origin) }
  if (!tunerRows.value) return [playlist, epg]
  const rows: { file: string; url: string; label?: string }[] = []
  if (player.value === 'jellyfin') rows.push({ ...playlist, label: t('feeds.tuner.playlist') })
  // On its own port the tuner has one address, without the key; otherwise the keyed one.
  const port = status.value?.tunerPort
  if (f.tunerPort && port?.listening) rows.push({ file: 'tunerPort', url: tunerPortUrl(f, origin, port.port), label: t('feeds.tuner.address') })
  else rows.push({ file: 'tuner', url: tunerUrl(f, origin), label: t('feeds.tuner.address') })
  rows.push({ ...epg, label: t('feeds.tuner.guide') })
  return rows
})
const guideSteps = computed(() => Array.from({ length: guideStepCount(player.value) }, (_, i) => i + 1))

async function copy(u: { file: string; url: string }) {
  copyFailed.value = false
  if (await copyText(u.url)) {
    copied.value = u.file
    setTimeout(() => { if (copied.value === u.file) copied.value = '' }, 1500)
  } else {
    copyFailed.value = true
  }
}

async function copyQuick(q: { kind: string; url: string }) {
  copyFailed.value = false
  if (await copyText(q.url)) {
    copied.value = 'q-' + q.kind
    setTimeout(() => { if (copied.value === 'q-' + q.kind) copied.value = '' }, 1500)
  } else {
    error.value = t('feeds.copyFailed')
  }
}

onMounted(async () => {
  closeEl.value?.focus()
  try {
    if (!boxStore.loaded) await boxStore.load()
  } catch { /* the store keeps what it has */ }
  try {
    const [list, settings, health] = await Promise.all([api.stream.feeds.list(), api.settings.get().catch(() => null), api.health().catch(() => null)])
    feeds.value = list.feeds
    const field = settings?.sections.flatMap((s) => s.fields).find((f) => f.key === 'network.allowedHosts')
    allowedHosts.value = typeof field?.value === 'string' ? field.value.split(',').map((x) => x.trim()).filter(Boolean) : []
    const lan = health?.lanAddress ?? ''
    lanAddress.value = /^\d{1,3}(\.\d{1,3}){3}(:\d+)?$/.test(lan) && lan !== window.location.host ? lan : ''
    selectedId.value = feeds.value[0]?.id ?? null
    settingsOpen.value = !feeds.value.length
    player.value = rememberedPlayer(selectedId.value) ?? guessPlayer(feed.value) ?? player.value
    fill(feed.value)
    void poll()
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
})
onBeforeUnmount(() => {
  alive = false
  clearTimeout(timer)
  const back = opener
  if (back) setTimeout(() => { if (back.isConnected) back.focus() }, 0)
})
</script>

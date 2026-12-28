<!--
  IPTV → Channels (docs/archive/IPTV_PLAN.md, "Channels: the browsing screen"): the
  internet channels of every provider in one place. One navigation instead of
  source tabs and a group dropdown — "For you" (favourites, last played), "All",
  then each provider with its groups beneath it — and a large search in front.
  List · Tiles · Programme, switchable and remembered on this device (a device
  is one profile's), Tiles the default (docs/IPTV_REWORK.md §2). The channels
  are windowed (only the lines in view exist in the page) with an A–Z strip,
  and what runs now/next — or, for a radio station, the song its stream names —
  is asked only for the channels in view. The groups of a source are chips
  above its list; the same channel from several sources is listed once in
  "All", in a search and in folders, with "from n sources"; the header of a
  source or group says whether the bouquet made from it is in line.
  Keyboard: `/` searches, arrows move, Enter plays. A click plays on the TV (no
  bouquet is touched). A stream address — which may hold a login — never
  reaches this page. Providers are the Netcast sources and the playlists
  added in the Providers tab. A star is the profile's own favourite; favourites
  live in folders (made, renamed, ordered here; a channel is filed by the
  menu of its "⋯" or by dragging it onto a folder), and a channel or a group
  can be hidden, with a way back under "Hidden". Adult groups are only given
  by the backend to a profile that may see them and stay out of sight until
  asked for; groups in the language of the person come first.
-->
<template>
  <div>
    <p v-if="loading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-5 text-[14px] text-muted"><ErrorText /></p>
    <div v-else-if="openable.length === 0" class="mt-5" data-test="no-sources">
      <p v-if="sources.installed && sources.problem === 'no_sources'" class="rounded-sm border border-line bg-tile px-4 py-3 text-[13.5px] text-muted">{{ t('netcast.installedNoSources') }}</p>
      <p v-else-if="!sources.available" class="rounded-sm border border-line bg-tile px-4 py-3 text-[13.5px] text-muted">{{ t('netcast.none') }}</p>
      <p v-else class="text-[14px] text-muted">{{ t('netcast.noSources') }}</p>
      <div v-if="canManage" class="mt-3 flex flex-wrap gap-2">
        <button type="button" class="btn-primary" data-test="empty-add" @click="addOpen = true">{{ t('iptv.sources.add') }}</button>
        <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] text-text hover:bg-tile-2" @click="manageAt = ''">{{ t('iptv.sourcesSheet.manageAll') }}</button>
      </div>
    </div>

    <template v-else>
      <!-- search first -->
      <div class="flex flex-wrap items-center gap-2">
        <label class="relative min-w-[14rem] grow">
          <span class="sr-only">{{ t('iptv.channels.search') }}</span>
          <Icon name="search" :size="18" class="pointer-events-none absolute inset-y-0 start-3 my-auto text-faint" />
          <input
            ref="searchEl"
            v-model="query"
            type="search"
            class="w-full rounded-sm border border-line bg-field py-2.5 ps-10 pe-3 text-[15px] text-text"
            :placeholder="coarsePointer ? t('iptv.channels.search') : t('iptv.channels.searchHint')"
            :aria-keyshortcuts="'/'"
            @keydown.down.prevent="focusList"
            @keydown.esc="query = ''"
          />
        </label>
        <div class="flex rounded-sm border border-line" role="group" :aria-label="t('iptv.channels.viewLabel')">
          <button v-for="(v, vi) in VIEW_CHOICES" :key="v" type="button" class="p-2" :class="[vi === 0 ? 'rounded-s-sm' : 'border-s border-line', vi === VIEW_CHOICES.length - 1 ? 'rounded-e-sm' : '', view === v ? 'bg-tile-2 text-text' : 'text-muted hover:bg-tile-2']" :aria-pressed="view === v" :aria-label="t(`iptv.channels.view_${v}`)" :title="t(`iptv.channels.view_${v}`)" :data-test="`view-${v}`" @click="chooseView(v)"><Icon :name="v === 'tiles' ? 'grid' : v === 'list' ? 'list' : 'guide'" :size="18" /></button>
        </div>
        <button type="button" class="rounded-sm border border-line px-2.5 py-2 text-[13px] disabled:opacity-40" :class="selecting ? 'bg-tile-2 text-text' : 'text-muted hover:bg-tile-2'" :aria-pressed="selecting" :disabled="programme && !selecting" :title="programme ? t('iptv.channels.select.noProgramme') : undefined" data-test="select-mode" @click="toggleSelecting">{{ t('iptv.channels.select.mode') }}</button>
        <button type="button" class="inline-flex items-center gap-1.5 rounded-sm border border-line px-2.5 py-2 text-[13px] text-text hover:bg-tile-2" data-test="sources-sheet" @click="sheetFor = ''">
          {{ t('iptv.sourcesSheet.title') }}
          <span v-if="failedLists.length > 0" class="rounded-full bg-warn px-1.5 text-[11px] font-semibold text-bg" :aria-label="t('iptv.sources.problems', { n: failedLists.length }, failedLists.length)">{{ number(failedLists.length) }}</span>
        </button>
      </div>

      <p v-if="!canControl" class="mt-2 text-[12.5px] text-faint">{{ t('netcast.readOnlyHint') }}</p>
      <p v-if="error" class="mt-2 text-[13px] text-warn" role="alert">{{ error }}</p>
      <ul v-if="failedLists.length > 0" class="mt-2 flex flex-col gap-1" data-test="provider-failed">
        <li v-for="f in failedLists" :key="f.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-sm border border-line-soft bg-tile px-3 py-2 text-[13px]">
          <span class="text-warn" role="alert">{{ t('iptv.channels.providerFailed', { name: f.name }) }}</span>
          <span class="min-w-0 break-words text-muted">{{ f.message }}</span>
          <span class="ms-auto flex gap-1">
            <button type="button" class="rounded-sm border border-line px-2 py-0.5 hover:bg-tile-2" :disabled="opening.has(f.id)" @click="retryProvider(f.id)">{{ t('common.retry') }}</button>
            <button v-if="canManage" type="button" class="rounded-sm border border-line px-2 py-0.5 hover:bg-tile-2" data-test="banner-settings" @click="manageAt = f.id">{{ t('iptv.sources.settings') }}</button>
          </span>
        </li>
      </ul>

      <div class="mt-3 flex gap-4 below-md:flex-col">
        <!-- navigation: a column, on a phone folded behind a button -->
        <nav class="w-56 shrink-0 below-md:w-auto" :aria-label="t('iptv.channels.navLabel')">
          <button type="button" class="hidden w-full items-center justify-between rounded-sm border border-line px-3 py-2 text-[14px] below-md:flex" :aria-expanded="navOpen" aria-controls="iptv-nav-list" @click="navOpen = !navOpen">
            <span class="truncate">{{ scopeLabel }}</span>
            <span aria-hidden="true">{{ navOpen ? '▴' : '▾' }}</span>
          </button>
          <div id="iptv-nav-list" :class="navOpen ? '' : 'below-md:hidden'">
          <div class="mb-2 mt-1 flex rounded-sm border border-line" role="group" :aria-label="t('iptv.sources.kindLabel')">
            <button v-for="(k, ki) in KINDS" :key="k" type="button" class="grow px-2 py-1 text-[13px]" :class="[ki === 0 ? 'rounded-s-sm' : 'border-s border-line', ki === KINDS.length - 1 ? 'rounded-e-sm' : '', kind === k ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:bg-tile-2']" :aria-pressed="kind === k" :data-test="`kind-${k}`" @click="chooseKind(k)">{{ t(`iptv.sources.kind_${k}`) }}</button>
          </div>
          <h2 class="px-3 pb-1 text-[11.5px] font-semibold uppercase tracking-wide text-faint">{{ t('iptv.sources.mine') }}</h2>
          <ul class="space-y-0.5">
            <li v-for="n in navItems" :key="n.id">
              <button type="button" class="flex w-full items-center justify-between gap-2 rounded-sm px-3 py-1.5 text-start text-[14px]" :class="[n.active ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:bg-tile', n.drop !== undefined && dropOver === n.drop ? 'ring-2 ring-accent' : '']" :aria-current="n.active ? 'true' : undefined" @click="go(n.scope)" @dragover="n.drop !== undefined && allowDrop($event, n.drop)" @dragleave="dropOver = null" @drop="n.drop !== undefined && dropOn(n.drop, $event)">
                <span class="truncate">{{ n.label }}</span>
                <span v-if="n.count !== undefined" class="shrink-0 text-[12px] text-faint">{{ number(n.count) }}</span>
              </button>
              <ul v-if="n.groups" class="mb-1 ms-3 border-s border-line-soft ps-2">
                <li v-for="g in n.groups" :key="g.name">
                  <button type="button" class="flex w-full items-center justify-between gap-2 rounded-sm px-2 py-1 text-start text-[13px]" :class="[g.active ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:bg-tile', g.drop !== undefined && dropOver === g.drop ? 'ring-2 ring-accent' : '']" :aria-current="g.active ? 'true' : undefined" @click="go(g.scope)" @dragover="g.drop !== undefined && allowDrop($event, g.drop)" @dragleave="dropOver = null" @drop="g.drop !== undefined && dropOn(g.drop, $event)">
                    <span class="truncate">{{ g.name || '—' }}</span>
                    <span class="shrink-0 text-[11.5px] text-faint">{{ number(g.count) }}</span>
                  </button>
                </li>
              </ul>
            </li>
          </ul>
          <h2 class="mt-3 px-3 pb-1 text-[11.5px] font-semibold uppercase tracking-wide text-faint">{{ t('iptv.sources.heading') }}</h2>
          <IptvSourceList :netcast="netcastRows" :own="ownRows" :can-manage="canManage" @select="selectSource" @refresh="refreshSource" @programme="(sid) => (sheetFor = sid)" @settings="(sid) => (manageAt = sid)" @add="addOpen = true" />
          </div>
          <div class="mt-3 space-y-1 px-3 text-[13px]">
            <button v-if="lib.hidden.length > 0" type="button" class="block w-full rounded-sm py-1 text-start" :class="scope.kind === 'hidden' ? 'font-semibold text-text' : 'text-muted hover:text-text'" :aria-current="scope.kind === 'hidden' ? 'true' : undefined" @click="go({ kind: 'hidden' })">{{ t('iptv.channels.hiddenCount', { n: number(lib.hidden.length) }) }}</button>
            <label v-if="lib.adultAllowed && anyAdult" class="flex items-center gap-2 py-1 text-muted">
              <input type="checkbox" :checked="showAdult" @change="setShowAdult(($event.target as HTMLInputElement).checked)" />
              {{ t('iptv.channels.showAdult') }}
            </label>
          </div>
          <details v-if="unavailable.length > 0" class="mt-4 px-3 text-[12.5px] text-muted">
            <summary class="cursor-pointer">{{ t('netcast.unavailable', { n: unavailable.length }) }}</summary>
            <ul class="mt-1 space-y-0.5">
              <li v-for="s in unavailable" :key="s.id"><span class="text-text">{{ s.name }}</span> — {{ t(s.state === 'waiting' ? 'netcast.reasonWaiting' : 'netcast.reasonUnsupported') }}</li>
            </ul>
          </details>
        </nav>

        <div class="min-w-0 grow">
          <p v-if="fetchedNote" class="mb-2 text-[12.5px] text-faint">{{ fetchedNote }}</p>
          <p v-if="opening.size > 0" class="mb-2 text-[13.5px] text-muted">{{ t('netcast.opening') }}</p>

          <!-- For you: the last played first (what the person came back for), then the favourites -->
          <template v-if="forYou">
            <section v-if="recentRows.length > 0" aria-labelledby="iptv-recent">
              <h2 id="iptv-recent" class="text-[16px] font-semibold">{{ t('netcast.recent') }}</h2>
              <div class="mt-2 grid gap-3" :style="{ gridTemplateColumns: `repeat(auto-fill, minmax(${TILE_MIN_WIDTH}px, 1fr))` }">
                <NetcastTile v-for="r in recentRows.slice(0, RECENT_SHOWN)" :key="r.key" :row="r" :guide="guide[r.key]" :now-sec="nowSec" :playing="current?.key === r.key" :busy="starting === r.key" :can-play="canControl" :clock="clock" :from="fromOf(r)" :title="radioTitle[r.key]" :variant="variantOf(r)" :favourite="favouriteOf(r)" show-source @play="activate(r)" :selecting="selecting" :selected="ticked.has(r.key)" @variant="nextVariant(r)" @favourite="toggleFavourite(r)" menu draggable details @details="openDetail(r)" @menu="openMenu(r, $event)" @drag="onDrag(r, $event)" />
              </div>
            </section>
            <section v-if="favRows.length > 0" :class="recentRows.length > 0 ? 'mt-6' : ''" aria-labelledby="iptv-fav">
              <div class="flex items-baseline gap-3">
                <h2 id="iptv-fav" class="text-[16px] font-semibold">{{ t('netcast.favourites') }}</h2>
                <span class="text-[12.5px] text-faint">{{ number(favRows.length) }}</span>
                <button v-if="favRows.length > SHELF" type="button" class="rounded-sm px-2 py-0.5 text-[13px] text-accent hover:bg-tile-2" @click="go({ kind: 'fav' })">{{ t('netcast.showAll') }}</button>
              </div>
              <div class="mt-2 grid gap-3" :style="{ gridTemplateColumns: `repeat(auto-fill, minmax(${TILE_MIN_WIDTH + 16}px, 1fr))` }">
                <NetcastTile v-for="r in favByName.slice(0, SHELF)" :key="r.key" :row="r" :guide="guide[r.key]" :now-sec="nowSec" :playing="current?.key === r.key" :busy="starting === r.key" :can-play="canControl" :clock="clock" :from="fromOf(r)" :title="radioTitle[r.key]" :variant="variantOf(r)" :favourite="true" show-source @play="activate(r)" :selecting="selecting" :selected="ticked.has(r.key)" @variant="nextVariant(r)" @favourite="toggleFavourite(r)" menu draggable details @details="openDetail(r)" @menu="openMenu(r, $event)" @drag="onDrag(r, $event)" />
              </div>
            </section>
            <div v-if="favRows.length === 0 && recentRows.length === 0" class="rounded-sm border border-line bg-tile px-4 py-5">
              <h2 class="text-[15px] font-semibold">{{ t('iptv.channels.foryouEmptyTitle') }}</h2>
              <p class="mt-1 text-[13.5px] text-muted">{{ t('iptv.channels.foryouEmpty') }}</p>
              <button type="button" class="mt-3 rounded-sm border border-line px-3 py-1.5 text-[14px] text-text hover:bg-tile-2" @click="go({ kind: 'all' })">{{ t('iptv.channels.browseAll') }}</button>
            </div>
          </template>

          <!-- the favourites by folder -->
          <template v-else-if="favView">
            <div class="mb-3 flex flex-wrap items-center gap-3">
              <h2 class="text-[15px] font-semibold text-text">{{ scopeLabel }}</h2>
              <span class="text-[13px] text-muted" aria-live="polite">{{ t('netcast.summary', { n: number(favRows.length) }, favRows.length) }}</span>
              <form class="ms-auto flex items-center gap-1" @submit.prevent="createFolder">
                <input v-model="newFolderName" type="text" maxlength="80" class="w-44 rounded-sm border border-line bg-field px-2 py-1 text-[13.5px]" :aria-label="t('iptv.channels.folderName')" :placeholder="t('iptv.channels.folderName')" />
                <button type="submit" class="rounded-sm border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2" :disabled="newFolderName.trim() === ''">{{ t('iptv.channels.newFolderShort') }}</button>
              </form>
            </div>
            <div v-if="programme && !programmeFolder" class="mb-3 rounded-sm border border-line bg-tile px-4 py-4" data-test="programme-folder-hint">
              <p class="text-[14px] text-text">{{ t('iptv.channels.programmeFolders') }}</p>
              <p class="mt-1 text-[13px] text-muted">{{ t('iptv.channels.programmeFoldersHint') }}</p>
              <button type="button" class="mt-3 rounded-sm border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2" @click="chooseView('tiles')">{{ t('iptv.channels.view_tiles') }}</button>
            </div>
            <p v-if="lib.folders.length > 0 || favRows.length > 0" class="mb-3 text-[12.5px] text-faint">{{ t(coarsePointer ? 'iptv.channels.dragHintTouch' : 'iptv.channels.dragHint') }}</p>
            <p v-if="!canManage && lib.folders.length > 0" class="mb-3 text-[12.5px] text-faint">{{ t('iptv.channels.folderBouquetNoRight') }}</p>
            <p v-if="favRows.length === 0 && lib.folders.length === 0 && missing.length === 0" class="text-[14px] text-muted">{{ t('iptv.channels.foryouEmpty') }}</p>
            <section v-for="sec in sections" :key="sec.id" class="mb-6 rounded-sm" :class="dropOver === sec.id ? 'ring-2 ring-accent' : ''" :aria-label="sec.name ?? t('iptv.channels.noFolder')" @dragover="allowDrop($event, sec.id)" @dragleave="dropOver = null" @drop="dropOn(sec.id, $event)">
              <div class="mb-2 flex flex-wrap items-center gap-2">
                <form v-if="renaming?.id === sec.id" class="flex items-center gap-1" @submit.prevent="renameFolder">
                  <input v-model="renaming.name" type="text" maxlength="80" class="rounded-sm border border-line bg-field px-2 py-1 text-[14px]" :aria-label="t('iptv.channels.folderName')" @keydown.esc="renaming = null" />
                  <button type="submit" class="rounded-sm border border-line px-2 py-1 text-[13px] hover:bg-tile-2">{{ t('iptv.channels.save') }}</button>
                </form>
                <h3 v-else class="text-[15px] font-semibold">{{ sec.name ?? t('iptv.channels.noFolder') }}</h3>
                <span class="text-[12.5px] text-faint">{{ number(sec.items.length) }}</span>
                <template v-if="sec.id > 0 && renaming?.id !== sec.id">
                  <!-- the one action this view is for, then the guide, then the rest in a menu -->
                  <button v-if="canManage" type="button" class="btn-primary ms-auto px-3 py-1 text-[13px]" :title="t('iptv.channels.folderBouquetHint')" :disabled="sec.items.length === 0 || folderBusy === sec.id" data-test="folder-bouquet" @click="folderToBouquet(sec.id)">{{ t('iptv.channels.folderBouquet') }}</button>
                  <button type="button" class="rounded-sm px-1.5 py-0.5 below-md:px-2.5 below-md:py-2 text-[12.5px] text-accent hover:bg-tile-2" :class="canManage ? '' : 'ms-auto'" :aria-expanded="gridFolder === sec.id" :disabled="sec.items.length === 0" @click="gridFolder = gridFolder === sec.id ? 0 : sec.id">{{ t('iptv.channels.folderGuide') }}</button>
                  <span class="relative">
                    <button type="button" class="rounded-sm px-2 py-0.5 below-md:px-2.5 below-md:py-2 text-[14px] text-muted hover:bg-tile-2" aria-haspopup="menu" :aria-expanded="folderMenu === sec.id" :aria-label="t('iptv.channels.folderMenu', { name: sec.name })" data-test="folder-menu" @click="folderMenu = folderMenu === sec.id ? 0 : sec.id" @keydown.esc="folderMenu = 0">⋯</button>
                    <div v-if="folderMenu === sec.id" class="absolute z-20 mt-1 w-48 rounded-sm border border-line bg-side p-1 text-[13.5px] shadow-lg" style="inset-inline-end: 0" role="menu" @keydown.esc="folderMenu = 0">
                      <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" @click="renaming = { id: sec.id, name: sec.name ?? '' }; folderMenu = 0">{{ t('iptv.channels.rename') }}</button>
                      <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2 disabled:text-faint" :disabled="sec.items.length < 2" data-test="folder-order-open" @click="ordering = sec.id; folderMenu = 0">{{ t('iptv.order.change') }}</button>
                      <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2 disabled:text-faint" :disabled="lib.folders[0]?.id === sec.id" @click="moveFolder(sec.id, -1); folderMenu = 0">{{ t('iptv.channels.folderUp', { name: sec.name }) }}</button>
                      <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2 disabled:text-faint" :disabled="lib.folders[lib.folders.length - 1]?.id === sec.id" @click="moveFolder(sec.id, 1); folderMenu = 0">{{ t('iptv.channels.folderDown', { name: sec.name }) }}</button>
                      <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start text-warn hover:bg-tile-2" @click="deleting = sec.id; folderMenu = 0">{{ t('iptv.channels.deleteFolder') }}</button>
                    </div>
                  </span>
                  <span v-if="deleting === sec.id" class="flex w-full items-center justify-end gap-1 text-[12.5px] text-muted">
                    {{ t('iptv.channels.deleteFolderHint') }}
                    <button type="button" class="rounded-sm border border-line px-2 py-0.5 text-warn hover:bg-tile-2" @click="deleteFolder(sec.id)">{{ t('iptv.channels.deleteFolderConfirm') }}</button>
                    <button type="button" class="rounded-sm px-2 py-0.5 hover:bg-tile-2" @click="deleting = 0">{{ t('iptv.channels.cancel') }}</button>
                  </span>
                </template>
              </div>
              <p v-if="folderNote && folderNoteFor === sec.id" class="mb-2 text-[12.5px] text-warn" role="status">{{ folderNote }}</p>
              <IptvFolderLink v-if="sec.id > 0 && canManage" :folder-id="sec.id" :reopen="reopenProviders" :version="linkVersion" @changed="linkVersion++" />
              <IptvFolderOrder v-if="sec.id > 0 && ordering === sec.id" :key="sec.id" :folder-id="sec.id" :name="sec.name ?? ''" :items="orderItems(sec)" @saved="loadLibrary" @done="ordering = 0; linkVersion++" />
              <IptvFolderGrid v-if="sec.id > 0 && (gridFolder === sec.id || programmeFolder)" :key="sec.id" class="mb-3" :folder-id="sec.id" :name="sec.name ?? ''" @close="gridFolder = 0; if (programme) chooseView('tiles')" />
              <p v-if="sec.items.length === 0" class="rounded-sm border border-dashed border-line px-3 py-4 text-[13px] text-faint">{{ t('iptv.channels.dropHere') }}</p>
              <div v-else-if="(ordering > 0 && ordering === sec.id) || (programme && sec.id > 0 && programmeFolder)" class="hidden" aria-hidden="true" />
              <div v-else-if="mode === 'tiles'" class="grid gap-3" :style="{ gridTemplateColumns: `repeat(auto-fill, minmax(${TILE_MIN_WIDTH}px, 1fr))` }">
                <NetcastTile v-for="r in displayItems(sec.items)" :key="r.key" :row="r" :guide="guide[r.key]" :now-sec="nowSec" :playing="current?.key === r.key" :busy="starting === r.key" :can-play="canControl" :clock="clock" :from="fromOf(r)" :title="radioTitle[r.key]" :variant="variantOf(r)" :favourite="true" show-source @play="activate(r)" :selecting="selecting" :selected="ticked.has(r.key)" @variant="nextVariant(r)" @favourite="toggleFavourite(r)" menu draggable details @details="openDetail(r)" @menu="openMenu(r, $event)" @drag="onDrag(r, $event)" />
              </div>
              <div v-else>
                <IptvChannelRow v-for="r in displayItems(sec.items)" :key="r.key" :row="r" :guide="guide[r.key]" :now-sec="nowSec" :playing="current?.key === r.key" :busy="starting === r.key" :can-play="canControl" :clock="clock" :from="fromOf(r)" :title="radioTitle[r.key]" :variant="variantOf(r)" :favourite="true" show-source @play="activate(r)" :selecting="selecting" :selected="ticked.has(r.key)" @variant="nextVariant(r)" @favourite="toggleFavourite(r)" menu draggable details @details="openDetail(r)" @menu="openMenu(r, $event)" @drag="onDrag(r, $event)" />
              </div>
            </section>
            <section v-if="missing.length > 0 && (scope.kind !== 'fav' || scope.folder === undefined)" class="mb-6" aria-labelledby="iptv-missing">
              <h3 id="iptv-missing" class="mb-1 text-[15px] font-semibold">{{ t('iptv.channels.missing') }}</h3>
              <p class="mb-2 text-[12.5px] text-faint">{{ t('iptv.channels.missingHint') }}</p>
              <ul class="space-y-1">
                <li v-for="f in missing" :key="f.provider + f.channel" class="flex flex-wrap items-center gap-2 rounded-sm border border-line px-3 py-2 text-[13.5px] opacity-80">
                  <span class="min-w-0 grow truncate text-muted">{{ f.name }} <span class="text-faint">· {{ providerName(f.provider) }}</span></span>
                  <button v-if="replacementFor(f)" type="button" class="rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2" @click="replace(f, replacementFor(f)!)">{{ t('iptv.channels.useOther', { source: replacementFor(f)!.source }) }}</button>
                  <button type="button" class="rounded-sm px-2 py-0.5 text-muted hover:bg-tile-2" @click="dropMissing(f)">{{ t('iptv.channels.removeFavourite') }}</button>
                </li>
              </ul>
            </section>
          </template>

          <!-- what the profile hid, and the way back -->
          <template v-else-if="hiddenView">
            <h2 class="text-[15px] font-semibold text-text">{{ t('iptv.channels.hiddenTitle') }}</h2>
            <p class="mb-3 mt-1 text-[13px] text-muted">{{ t('iptv.channels.hiddenIntro') }}</p>
            <p v-if="lib.hidden.length === 0" class="text-[14px] text-muted">{{ t('iptv.channels.hiddenNone') }}</p>
            <ul v-else class="space-y-1">
              <li v-for="h in lib.hidden" :key="h.kind + h.provider + h.key" class="flex flex-wrap items-center gap-2 rounded-sm border border-line px-3 py-2 text-[13.5px]">
                <span class="shrink-0 rounded-sm bg-tile-2 px-1.5 text-[11.5px] text-muted">{{ t(h.kind === 'group' ? 'iptv.channels.hiddenGroup' : 'iptv.channels.hiddenChannel') }}</span>
                <span class="min-w-0 grow truncate">{{ h.name || '—' }} <span class="text-faint">· {{ providerName(h.provider) }}</span></span>
                <button type="button" class="rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2" @click="hideItem(h.kind, h.provider, h.key, h.name, false)">{{ t('iptv.channels.showAgain') }}</button>
              </li>
            </ul>
          </template>

          <!-- everything else: one windowed list of tiles or lines -->
          <template v-else>
            <div class="mb-2 flex flex-wrap items-baseline gap-x-3 gap-y-1 text-[13px] text-muted">
              <h2 class="text-[15px] font-semibold text-text">{{ query.trim() ? t('iptv.channels.results') : scopeLabel }}</h2>
              <span aria-live="polite">{{ t('netcast.summary', { n: number(filtered.length) }, filtered.length) }}</span>
              <button v-if="!programmeChannels && !programmeNote && listed.length > 0" type="button" class="rounded-sm border border-line px-2 py-0.5 text-[13px] text-text hover:bg-tile-2 disabled:opacity-40" :disabled="guideChecking" :title="t('iptv.guideCheck.checkTitle')" data-test="guide-check" @click="checkGuide">{{ guideChecking ? t('iptv.guideCheck.checking', { n: number(Math.min(listed.length, GUIDE_CHECK_MAX)) }, Math.min(listed.length, GUIDE_CHECK_MAX)) : t('iptv.guideCheck.check') }}</button>
              <button v-if="scope.kind === 'source' && canManage && !query.trim()" type="button" class="ms-auto rounded-sm px-2 py-0.5 text-[13px] text-accent hover:bg-tile-2" data-test="source-bouquet" @click="sourceToBouquet((scope as { sid: string }).sid, (scope as { group?: string }).group)">{{ t('iptv.channels.makeBouquet') }}</button>
            </div>
            <div v-if="guideInfo || guideError" class="mb-2 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-sm border border-line-soft bg-tile px-3 py-2 text-[13px]" data-test="guide-summary">
              <p v-if="guideError" class="text-warn" role="alert">{{ t('iptv.guideCheck.failed', { message: guideError }) }}</p>
              <template v-if="guideInfo">
                <p class="font-semibold text-text" role="status">{{ t('iptv.guideCheck.summary', { have: number(guideInfo.have), all: number(guideInfo.all), none: number(guideInfo.none) }) }}</p>
                <p v-if="guideInfo.capped" class="text-muted">{{ t('iptv.guideCheck.capped', { max: number(GUIDE_CHECK_MAX), n: number(guideInfo.capped) }) }}</p>
                <p v-if="guideInfo.loading" class="text-muted">{{ t('iptv.guideCheck.loadingNote') }}</p>
                <p v-else-if="guideInfo.unknown > 0" class="text-muted">{{ t('iptv.guideCheck.unknownNote', { n: number(guideInfo.unknown) }) }}</p>
                <label class="flex items-center gap-2 text-text"><input v-model="onlyMissing" type="checkbox" data-test="guide-only-missing" /> {{ t('iptv.guideCheck.onlyMissing') }}</label>
                <button type="button" class="ms-auto rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2" data-test="guide-hide" @click="hideGuideMarks">{{ t('iptv.guideCheck.done') }}</button>
              </template>
            </div>
            <IptvFolderLink v-if="scopeSource && canManage && !query.trim()" :source="scopeSource" :reopen="reopenProviders" :version="linkVersion" @changed="linkVersion++" />
            <IptvGroupChips v-if="scope.kind === 'source' && !query.trim()" :groups="groupChips" :active="scope.group" @pick="pickGroup" />
            <p v-if="filtered.length === 0 && opening.size === 0 && !programmeNote" class="mt-5 text-[14px] text-muted">{{ t('netcast.noMatch') }}</p>
            <div v-else-if="programmeNote" class="rounded-sm border border-line bg-tile px-4 py-4" data-test="programme-big">
              <p class="text-[14px] text-text">{{ t('iptv.channels.programmeFolders') }}</p>
              <p class="mt-1 text-[13px] text-muted">{{ t('iptv.channels.programmeFoldersHint') }}</p>
              <div class="mt-3 flex flex-wrap gap-2">
                <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2" data-test="programme-to-tiles" @click="chooseView('tiles')">{{ t('iptv.channels.view_tiles') }}</button>
                <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2" data-test="programme-to-fav" @click="chooseView('tiles'); go({ kind: 'fav' })">{{ t('netcast.favourites') }}</button>
              </div>
            </div>
            <IptvFolderGrid v-else-if="programmeChannels" :key="programmeKey" :name="scopeLabel" :items="programmeChannels" @close="chooseView('tiles')" />
            <div v-else class="relative flex gap-1">
              <div
                ref="scroller"
                class="min-w-0 grow overflow-y-auto"
                :style="{ height: 'max(26rem, calc(100dvh - 18rem))' }"
                role="group"
                :aria-label="scopeLabel"
                @scroll.passive="onScroll"
                @keydown="onKeydown"
              >
                <div :style="{ height: `${range.start * lineH}px` }" aria-hidden="true" />
                <div v-for="(line, li) in visibleLines" :key="range.start + li" :style="mode === 'tiles' ? { height: `${lineH}px`, gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` } : { height: `${lineH}px` }" :class="mode === 'tiles' ? 'grid content-start gap-3 pe-1' : 'flex items-center'">
                  <template v-for="(r, ci) in line" :key="r.key">
                    <NetcastTile v-if="mode === 'tiles'" :data-idx="(range.start + li) * cols + ci" :row="r" :guide="guide[r.key]" :guide-state="guideStateOf(r)" :now-sec="nowSec" :playing="current?.key === r.key" :busy="starting === r.key" :can-play="canControl" :clock="clock" :from="fromOf(r)" :title="radioTitle[r.key]" :variant="variantOf(r)" :favourite="favouriteOf(r)" :tab="(range.start + li) * cols + ci === cursor ? 0 : -1" :show-source="mixed" @play="activate(r)" :selecting="selecting" :selected="ticked.has(r.key)" @variant="nextVariant(r)" @favourite="toggleFavourite(r)" menu draggable details @details="openDetail(r)" @menu="openMenu(r, $event)" @drag="onDrag(r, $event)" />
                    <IptvChannelRow v-else :data-idx="range.start + li" class="w-full" :row="r" :guide="guide[r.key]" :guide-state="guideStateOf(r)" :now-sec="nowSec" :playing="current?.key === r.key" :busy="starting === r.key" :can-play="canControl" :clock="clock" :from="fromOf(r)" :title="radioTitle[r.key]" :variant="variantOf(r)" :favourite="favouriteOf(r)" :tab="range.start + li === cursor ? 0 : -1" :show-source="mixed" @play="activate(r)" :selecting="selecting" :selected="ticked.has(r.key)" @variant="nextVariant(r)" @favourite="toggleFavourite(r)" menu draggable details @details="openDetail(r)" @menu="openMenu(r, $event)" @drag="onDrag(r, $event)" />
                  </template>
                </div>
                <div :style="{ height: `${Math.max(0, lines.length - range.end) * lineH}px` }" aria-hidden="true" />
              </div>
              <!-- the A–Z strip -->
              <IptvLetterStrip v-if="showStrip" :present="[...starts.keys()]" @jump="jumpTo" />
            </div>
          </template>
        </div>
      </div>
    </template>

    <IptvAddSource v-if="addOpen" :netcast-installed="sources.installed || sources.available" @close="addOpen = false" @added="reloadSources" />
    <IptvManageSources
      v-if="manageAt !== null"
      :initial="manageAt || undefined"
      :counts="counts"
      :problems="providerFailed"
      :read-list="readList"
      @close="manageAt = null"
      @changed="reloadSources"
      @add="addOpen = true"
      @open="openFromManage"
      @guides="manageAt = null; sheetFor = ''"
    />
    <IptvSourcesSheet
      v-if="sheetFor !== null"
      :sources="openable"
      :problems="failedLists"
      :focus="sheetFor || undefined"
      :can-manage="canManage"
      :read-list="readList"
      @close="sheetFor = null"
      @retry="retryProvider"
      @manage="(sid) => { sheetFor = null; manageAt = sid ?? '' }"
    />

    <IptvRowMenu
      v-if="menu"
      :name="menu.row.c.name"
      :group="menu.row.c.group"
      :folders="lib.folders"
      :folder="favOfRow(menu.row)?.folderId ?? -1"
      :anchor="menu.anchor"
      :error="menuError"
      @close="closeMenu"
      @folder="menuFolder"
      @create="menuCreate"
      :can-bouquet="canManage"
      @bouquet="menuBouquet"
      :can-watch="menu.row.c.scheme === 'http' || menu.row.c.scheme === 'https'"
      @watch="menuWatch"
      @hide="menuHide(false)"
      @hide-group="menuHide(true)"
    />

    <IptvFolderBouquet
      v-if="bouquetPanel"
      :key="bouquetPanel.list.token"
      :list="bouquetPanel.list"
      :folder-name="bouquetPanel.name"
      :bouquets="bouquetPanel.bouquets"
      :editor="bouquetPanel.editor"
      @close="bouquetPanel = null"
      @reread="rereadForPanel"
      @done="linkVersion++"
    />

    <IptvLookSheet v-if="looking" :rows="looking" @close="looking = null" />

    <IptvSelectionBar
      v-if="selecting"
      :count="ticked.size"
      :folders="lib.folders"
      :busy="pickBusy"
      :error="pickError"
      @clear="ticked.clear()"
      @done="toggleSelecting"
      :can-bouquet="canManage"
      @bouquet="selectionToBouquet(pickedRows())"
      @look="looking = pickedRows().map((r) => ({ provider: r.provider, channel: refOf(r) }))"
      @folder="fileMany"
      @create="fileManyNew"
    />

    <IptvStarNote
      v-if="starNote"
      :name="starNote.row.c.name"
      :folders="lib.folders"
      :error="starNoteError"
      @close="starNote = null"
      @folder="starNoteFolder"
      @create="starNoteCreate"
    />

    <IptvChannelDetail
      v-if="detail"
      :row="detail"
      :favourite="favouriteOf(detail)"
      :playing="current?.key === detail.key"
      :busy="starting === detail.key"
      :can-play="canControl"
      :can-manage="canManage"
      can-hide
      :watch-on-open="watchOnOpen"
      @close="detail = null"
      @hide="hideFromSheet(detail)"
      @bouquet="selectionToBouquet([detail])"
      @bouquet-changed="linkVersion++"
      @play="play(detail)"
      @favourite="toggleFavourite(detail)"
      @menu="openMenu(detail, $event)"
    />

    <!-- what plays on the TV now -->
    <div v-if="current" class="sticky bottom-0 z-20 -mx-6 mt-6 border-t border-line bg-side px-6 py-2 below-md:-mx-4 below-md:px-4" role="region" :aria-label="t('netcast.nowPlaying')">
      <div class="flex items-center gap-3">
        <div class="h-10 w-16 shrink-0 overflow-hidden rounded-sm bg-tile-2"><NetcastLogo :token="current.token" :id="current.c.id" :name="current.c.name" :has-logo="true" /></div>
        <div class="min-w-0 grow">
          <p class="truncate text-[11.5px] text-onair">{{ t('netcast.nowPlaying') }}</p>
          <p class="truncate text-[14px] font-semibold text-text">{{ current.c.name }}<span v-if="current.c.variants && current.c.variants.length > 1" class="ms-2 text-[12px] font-normal text-muted">{{ current.c.variants[variantOf(current)] }}</span></p>
          <p v-if="guide[current.key]?.now" class="truncate text-[12.5px] text-muted">{{ clock(guide[current.key]!.now!.start) }} {{ guide[current.key]!.now!.title }}</p>
        </div>
        <button type="button" class="shrink-0 rounded-sm border border-line px-3 py-1.5 text-[14px] text-text hover:bg-tile-2" :aria-label="t('netcast.previous')" @click="step(-1)">‹</button>
        <button type="button" class="shrink-0 rounded-sm border border-line px-3 py-1.5 text-[14px] text-text hover:bg-tile-2" :aria-label="t('netcast.next')" @click="step(1)">›</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import Icon from '@/components/Icon.vue'
import IptvChannelDetail from '@/components/channels/IptvChannelDetail.vue'
import IptvAddSource from '@/components/channels/IptvAddSource.vue'
import IptvFolderGrid from '@/components/channels/IptvFolderGrid.vue'
import IptvManageSources from '@/components/channels/IptvManageSources.vue'
import IptvSourceList from '@/components/channels/IptvSourceList.vue'
import type { SourceRowModel } from '@/components/channels/IptvSourceRow.vue'
import IptvSourcesSheet from '@/components/channels/IptvSourcesSheet.vue'
import IptvChannelRow from '@/components/channels/IptvChannelRow.vue'
import IptvFolderBouquet from '@/components/channels/IptvFolderBouquet.vue'
import IptvFolderLink from '@/components/channels/IptvFolderLink.vue'
import IptvGroupChips from '@/components/channels/IptvGroupChips.vue'
import IptvLetterStrip from '@/components/channels/IptvLetterStrip.vue'
import IptvFolderOrder from '@/components/channels/IptvFolderOrder.vue'
import type { OrderItem } from '@/components/channels/IptvFolderOrder.vue'
import IptvLookSheet from '@/components/channels/IptvLookSheet.vue'
import IptvSelectionBar from '@/components/channels/IptvSelectionBar.vue'
import IptvStarNote from '@/components/channels/IptvStarNote.vue'
import IptvRowMenu from '@/components/channels/IptvRowMenu.vue'
import NetcastLogo from '@/components/channels/NetcastLogo.vue'
import NetcastTile from '@/components/channels/NetcastTile.vue'
import type { NetcastRow } from '@/components/channels/NetcastTile.vue'
import { useAuth } from '@/composables/useAuth'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment } from '@/lib/format'
import { dotOf, matchesChip, splitSources } from '@/lib/iptvSources'
import type { KindChip } from '@/lib/iptvSources'
import { GAP, LIST_LINE, STRIP_MIN, TILE_LINE, TILE_MIN_WIDTH, VIEW_CHOICES, buildSame, channelKey, columnsFor, compareNames, dedupeSame, effectiveMode, fromCount, isViewChoice, letterStarts, matchRank, moveCursor, nameRef, programmeFor, scrollFor, sectionsOf, sortGroups, sortKey, windowRange } from '@/lib/iptvChannels'
import type { SameIndex, ViewChoice, ViewMode } from '@/lib/iptvChannels'
import type { ChannelBouquet, IptvFavourite, IptvFolderList, IptvFolder, IptvHidden, IptvList, IptvPlay, NetcastHubSource, NetcastHubSources, NetcastNowNext, GuideState } from '@/api/types'

// What the list on the right shows: the start view, every provider, one
// provider (with a group), the profile's favourites (all, or one folder; 0 is
// "No folder"), or what it hid.
type Scope = { kind: 'foryou' } | { kind: 'all' } | { kind: 'fav'; folder?: number } | { kind: 'hidden' } | { kind: 'source'; sid: string; group?: string }

const SHELF = 12
const RECENT_SHOWN = 12
const GUIDE_RETRY_MS = 4000
const GUIDE_REFRESH_MS = 60000
const MODE_KEY = 'dreamhub.iptv.viewMode'
const ADULT_KEY = 'dreamhub.iptv.showAdult'

const { t, n: formatNumber, locale } = useI18n()
const { planErrorMessage } = usePlanError()
const { can } = useAuth()
const { timeZone } = useDisplayTimeZone()
const route = useRoute()
const router = useRouter()

const canControl = computed(() => can('control'))
const canManage = computed(() => can('channels.manage'))
const number = (v: number) => formatNumber(v)
const nowSec = ref(Date.now() / 1000)
const clock = (s: number) => formatMoment(s * 1000, 'time', locale.value, timeZone.value)

const sources = ref<NetcastHubSources>({ available: false, installed: false, sources: [] })
const loading = ref(true)
const failed = ref(false)
const error = ref('')

const openable = computed(() => sources.value.sources.filter((s) => s.state === 'ready' || s.state === 'fetch'))
const unavailable = computed(() => sources.value.sources.filter((s) => s.state === 'waiting' || s.state === 'unsupported'))

// --- the scope: what the list shows, kept in the address -------------------------

const scope = ref<Scope>({ kind: 'foryou' })
const query = ref(typeof route.query.q === 'string' ? route.query.q : '')
const navOpen = ref(false)

function scopeFromRoute(): Scope | null {
  const q = route.query
  const source = typeof q.source === 'string' ? q.source : ''
  if (source && openable.value.some((s) => s.id === source)) return { kind: 'source', sid: source, group: typeof q.group === 'string' ? q.group : undefined }
  if (q.scope === 'fav') {
    const folder = typeof q.folder === 'string' && /^\d+$/.test(q.folder) ? Number(q.folder) : undefined
    return { kind: 'fav', folder }
  }
  if (q.scope === 'all' || q.scope === 'foryou' || q.scope === 'hidden') return { kind: q.scope }
  return null
}
function go(s: Scope) {
  scope.value = s
  navOpen.value = false
  const next: Record<string, string> = { ...(route.query as Record<string, string>) }
  delete next.source
  delete next.group
  delete next.folder
  delete next.q
  if (s.kind === 'source') {
    next.source = s.sid
    if (s.group !== undefined) next.group = s.group
    delete next.scope
  } else {
    next.scope = s.kind
    if (s.kind === 'fav' && s.folder !== undefined) next.folder = String(s.folder)
  }
  void router.replace({ query: next })
}
watch(
  scope,
  () => {
    cursor.value = 0
    if (scroller.value) scroller.value.scrollTop = 0
    scrollTop.value = 0
    void ensureLoaded()
  },
  { deep: true },
)
// A result picked in the palette while this screen is open.
watch(
  () => [route.query.source, route.query.q, route.query.scope, route.query.group, route.query.folder],
  () => {
    if (loading.value) return
    const s = scopeFromRoute()
    if (s) scope.value = s
    if (typeof route.query.q === 'string') query.value = route.query.q
  },
)

const wantedSources = computed<NetcastHubSource[]>(() => {
  const s = scope.value
  if (s.kind === 'source') return openable.value.filter((o) => o.id === s.sid)
  // A source DreamHub loads itself ('fetch') is read on its own only when it was
  // open before, so a reload brings back what the person had open.
  const was = rememberedOpen()
  return openable.value.filter((o) => o.state === 'ready' || (o.state === 'fetch' && was.has(o.id)))
})

const OPEN_KEY = 'dreamhub.iptv.open'
function rememberedOpen(): Set<string> {
  try { return new Set<string>(JSON.parse(localStorage.getItem(OPEN_KEY) ?? '[]')) } catch { return new Set() }
}
function rememberOpen(id: string) {
  try {
    const was = rememberedOpen()
    if (was.has(id)) return
    was.add(id)
    localStorage.setItem(OPEN_KEY, JSON.stringify([...was].slice(-40)))
  } catch { /* not remembered */ }
}

// --- lists, per provider ---------------------------------------------------------

const lists = reactive<Record<string, IptvList & { fetched?: boolean }>>({})
const opening = reactive(new Set<string>())
// A provider whose list could not be opened, with the answer: said above the
// list with a way to try again, not only as a muted line in the navigation.
const providerFailed = reactive<Record<string, string>>({})
const failedLists = computed(() =>
  Object.entries(providerFailed).map(([id, message]) => ({ id, message, name: sources.value.sources.find((x) => x.id === id)?.name ?? id })),
)
async function retryProvider(id: string) {
  delete providerFailed[id]
  await ensureLoaded()
}

async function ensureLoaded() {
  error.value = ''
  await Promise.all(
    wantedSources.value.map(async (s) => {
      if (lists[s.id] || opening.has(s.id)) return
      opening.add(s.id)
      try {
        lists[s.id] = await api.netcast.read(s.id)
        rememberOpen(s.id)
        delete providerFailed[s.id]
      } catch (err) {
        providerFailed[s.id] = planErrorMessage(err)
      } finally {
        opening.delete(s.id)
      }
    }),
  )
}
// The backend keeps a list for a while and a few per profile; when it let one
// go, read it again rather than leave the screen dead until a reload.
const isGone = (err: unknown) => err instanceof ApiError && err.code === 'iptv_session_gone'
async function reopen(sid: string) {
  delete lists[sid]
  await ensureLoaded()
  return lists[sid]
}

watch(
  () => [scope.value.kind, query.value.trim() !== '', openable.value.length],
  () => {
    const k = scope.value.kind
    if (k === 'all' || k === 'fav' || (k !== 'source' && query.value.trim() !== '')) void ensureSame()
  },
)
watch(query, () => {
  cursor.value = 0
  if (scroller.value) scroller.value.scrollTop = 0
  scrollTop.value = 0
  if (query.value.trim()) void ensureLoaded()
})

const fetchedNote = computed(() => {
  const s = wantedSources.value.find((w) => lists[w.id]?.fetched)
  return s ? t('netcast.fetchedNote', { host: s.host ?? s.name }) : ''
})

// --- the rows ----------------------------------------------------------------------

const allRows = computed<NetcastRow[]>(() =>
  openable.value.flatMap((s) => {
    const l = lists[s.id]
    return l ? l.channels.map((c) => ({ key: `${s.id}:${c.id}`, sid: s.id, provider: s.ref ?? `netcast:${s.id}`, source: s.name, token: l.token, c })) : []
  }),
)
// A channel's identity at its provider; a list that gave none is known by name.
const refOf = (r: NetcastRow) => r.c.ref ?? nameRef(r.c.name)
// Every channel by its identity (and by name, for a favourite migrated by name).
const rowIndex = computed(() => {
  const m = new Map<string, NetcastRow>()
  for (const r of allRows.value) {
    m.set(channelKey(r.provider, refOf(r)), r)
    const k = channelKey(r.provider, nameRef(r.c.name))
    if (!m.has(k)) m.set(k, r)
  }
  return m
})
const byName = (a: NetcastRow, b: NetcastRow) => compareNames(a.c.name, b.c.name)
const forYou = computed(() => scope.value.kind === 'foryou' && query.value.trim() === '')
const hiddenView = computed(() => scope.value.kind === 'hidden' && query.value.trim() === '')
const favView = computed(() => scope.value.kind === 'fav' && query.value.trim() === '')
const searching = computed(() => query.value.trim() !== '')

// The channels of the chosen scope; a search looks in the provider chosen, or in all.
const scoped = computed(() => {
  const s = scope.value
  if (s.kind === 'fav') return s.folder === undefined ? favRows.value : favRows.value.filter((r) => folderOf(r) === s.folder)
  if (s.kind === 'source') {
    const rows = browsable.value.filter((r) => r.sid === s.sid)
    return s.group === undefined ? rows : rows.filter((r) => (r.c.group ?? '') === s.group)
  }
  return kind.value === 'all' ? browsable.value : browsable.value.filter((r) => chipSources.value.some((o) => o.id === r.sid))
})
const listed = computed<NetcastRow[]>(() => {
  const q = query.value.trim()
  if (!q) return dedupeRows([...scoped.value].sort(byName))
  const ranked: { r: NetcastRow; k: number }[] = []
  for (const r of scoped.value) {
    const k = Math.min(...[matchRank(r.c.name, q), matchRank(r.c.group ?? '', q) >= 0 ? 3 : -1].filter((v) => v >= 0), 9)
    if (k < 9) ranked.push({ r, k })
  }
  return dedupeRows(ranked.sort((a, b) => a.k - b.k || byName(a.r, b.r)).map((x) => x.r))
})

// --- Guide ✓ / ✗ per channel (docs/IPTV_REWORK.md, K2) ---------------------------------------
// "Check programme" asks the backend, for the channels the list shows (up to
// GUIDE_CHECK_MAX), whether a programme is found for each; the answer is a
// small mark on the tile or line and, if wanted, a filter to those without.
// Reading only: nothing is saved. An internet account is asked a few channels
// at a time, so some may come back "not checked yet".
const GUIDE_CHECK_MAX = 200
const guideMarks = reactive<Record<string, GuideState>>({})
const guideChecking = ref(false)
const guideInfo = ref<{ all: number; have: number; none: number; unknown: number; loading: boolean; capped: number } | null>(null)
const guideError = ref('')
const onlyMissing = ref(false)
const filtered = computed<NetcastRow[]>(() => (onlyMissing.value && guideInfo.value ? listed.value.filter((r) => guideMarks[r.key] === 'none') : listed.value))
const guideStateOf = (r: NetcastRow): GuideState | undefined => (guideInfo.value ? guideMarks[r.key] : undefined)
async function checkGuide() {
  const rows = listed.value.slice(0, GUIDE_CHECK_MAX)
  if (rows.length === 0 || guideChecking.value) return
  guideChecking.value = true
  guideError.value = ''
  try {
    const byRef = new Map(rows.map((r) => [channelKey(r.provider, refOf(r)), r]))
    const res = await api.netcast.guideState(rows.map((r) => ({ provider: r.provider, channel: refOf(r) })))
    for (const k of Object.keys(guideMarks)) delete guideMarks[k]
    let have = 0
    let none = 0
    let unknown = 0
    for (const c of res.channels) {
      const r = byRef.get(channelKey(c.provider, c.channel))
      if (!r) continue
      guideMarks[r.key] = c.state
      if (c.state === 'none') none++
      else if (c.state === 'unknown' || c.state === 'loading') unknown++
      else have++
    }
    guideInfo.value = { all: rows.length, have, none, unknown, loading: res.guideLoading, capped: listed.value.length > GUIDE_CHECK_MAX ? listed.value.length : 0 }
  } catch (e) {
    guideError.value = e instanceof Error ? e.message : ''
  } finally {
    guideChecking.value = false
  }
}
function hideGuideMarks() {
  guideInfo.value = null
  onlyMissing.value = false
  for (const k of Object.keys(guideMarks)) delete guideMarks[k]
}
// Another place, another list: the marks belong to the one that was checked.
watch([scope, query], hideGuideMarks)

// --- the same channel from several sources, once -------------------------------------
// "All", a search and the folders list a channel that several sources have
// once, with "from n sources"; inside a source it is listed as that source
// has it (docs/IPTV_REWORK.md §2). Which streams are the same channel is the
// backend's (the channel sheet's matching); where it cannot be asked, the
// channels are all listed.
const same = ref<SameIndex | null>(null)
let sameAsked = false
async function ensureSame() {
  if (sameAsked || openable.value.length < 2) return
  sameAsked = true
  try {
    same.value = buildSame((await api.netcast.sameChannels()).groups)
  } catch {
    sameAsked = false // asked again the next time the page needs it
  }
}
const dedupeActive = computed(() => scope.value.kind !== 'source')
const rowKeys = (r: NetcastRow) => [channelKey(r.provider, refOf(r)), channelKey(r.provider, nameRef(r.c.name))]
const dedupeRows = (rows: NetcastRow[]) => (dedupeActive.value ? dedupeSame(rows, rowKeys, same.value) : rows)
const fromOf = (r: NetcastRow) => (dedupeActive.value ? fromCount(r, rowKeys, same.value) : 1)
const displayItems = (rows: NetcastRow[]) => dedupeSame(rows, rowKeys, same.value)
// "All" and a search mix providers: then each channel names its own.
const mixed = computed(() => scope.value.kind !== 'source' && openable.value.length > 1)

const scopeLabel = computed(() => {
  const s = scope.value
  if (s.kind === 'foryou') return t('iptv.channels.forYou')
  if (s.kind === 'all') return t('netcast.all')
  if (s.kind === 'fav') return s.folder === undefined ? t('netcast.favourites') : `${t('netcast.favourites')} › ${s.folder === 0 ? t('iptv.channels.noFolder') : (lib.folders.find((f) => f.id === s.folder)?.name ?? '')}`
  if (s.kind === 'hidden') return t('iptv.channels.hiddenTitle')
  const name = openable.value.find((o) => o.id === s.sid)?.name ?? ''
  return s.group === undefined ? name : `${name} › ${s.group || '—'}`
})

interface NavGroup {
  name: string
  count: number
  active: boolean
  scope: Scope
  drop?: number
}
const navItems = computed(() => {
  const s = scope.value
  const items: { id: string; label: string; count?: number; active: boolean; scope: Scope; drop?: number; groups?: NavGroup[] }[] = [
    { id: 'foryou', label: t('iptv.channels.forYou'), active: s.kind === 'foryou', scope: { kind: 'foryou' } },
    {
      id: 'fav',
      label: t('netcast.favourites'),
      count: favRows.value.length,
      active: s.kind === 'fav' && s.folder === undefined,
      scope: { kind: 'fav' },
      drop: 0,
      groups: lib.folders.map((f) => ({
        name: f.name,
        count: favRows.value.filter((r) => folderOf(r) === f.id).length,
        active: s.kind === 'fav' && s.folder === f.id,
        scope: { kind: 'fav', folder: f.id } as Scope,
        drop: f.id,
      })),
    },
    { id: 'all', label: t('netcast.all'), active: s.kind === 'all', scope: { kind: 'all' } },
  ]
  return items
})
// The groups of a provider as the provider names them, those in the language of
// the person first; hidden groups and (unless asked for) adult ones are left out.
function groupsOf(l: IptvList, o: NetcastHubSource, current: string | undefined): NavGroup[] {
  const provider = o.ref ?? `netcast:${o.id}`
  const shown = l.groups.filter((g) => (showAdult.value || !g.adult) && !hiddenGroups.value.has(channelKey(provider, g.name)))
  return sortGroups(shown, locale.value, locale.value).map((g) => ({ name: g.name, count: g.count, active: current === g.name, scope: { kind: 'source', sid: o.id, group: g.name } as Scope }))
}

// --- the sources in the navigation: TV / Radio, rows with a ⋯ menu, Netcast as one ---------------

const KINDS: KindChip[] = ['all', 'tv', 'radio']
const KIND_KEY = 'dreamhub.iptv.kind'
function readKind(): KindChip {
  try {
    const v = localStorage.getItem(KIND_KEY)
    return v === 'tv' || v === 'radio' ? v : 'all'
  } catch {
    return 'all'
  }
}
const kind = ref<KindChip>(readKind())
function chooseKind(k: KindChip) {
  kind.value = k
  try {
    localStorage.setItem(KIND_KEY, k)
  } catch {
    /* only for this visit */
  }
  // a source that does not belong to the chip leaves the scope
  const s = scope.value
  if (s.kind === 'source' && !chipSources.value.some((o) => o.id === s.sid)) go({ kind: 'all' })
}
const chipSources = computed(() => openable.value.filter((o) => matchesChip(o, kind.value)))
const shownBySource = computed(() => {
  const m = new Map<string, number>()
  for (const r of browsable.value) m.set(r.sid, (m.get(r.sid) ?? 0) + 1)
  return m
})
const sourceRows = computed<SourceRowModel[]>(() => {
  const s = scope.value
  return chipSources.value.map((o) => {
    const l = lists[o.id]
    const active = s.kind === 'source' && s.sid === o.id
    return {
      source: o,
      count: l ? (shownBySource.value.get(o.id) ?? 0) : undefined,
      dot: dotOf(o, opening.has(o.id), providerFailed[o.id] !== undefined, !!l),
      activeAll: active && s.group === undefined,
      active,
      problem: providerFailed[o.id],
    }
  })
})
const netcastRows = computed(() => splitSources(sourceRows.value.map((r) => ({ ...r, kind: r.source.kind }))).netcast)
const ownRows = computed(() => splitSources(sourceRows.value.map((r) => ({ ...r, kind: r.source.kind }))).own)
function selectSource(sid: string, group?: string) {
  go(group === undefined ? { kind: 'source', sid } : { kind: 'source', sid, group })
}
// "Refresh" in a source's menu: read its list again from where it comes from.
async function refreshSource(sid: string) {
  delete lists[sid]
  delete providerFailed[sid]
  await readList(sid)
}
// The list of a source for the sheets (coverage, the channels' preview): the one that is open, or read now.
async function readList(sid: string): Promise<IptvList | undefined> {
  if (lists[sid]) return lists[sid]
  if (opening.has(sid)) return undefined
  opening.add(sid)
  try {
    lists[sid] = await api.netcast.read(sid)
    rememberOpen(sid)
    delete providerFailed[sid]
  } catch (err) {
    providerFailed[sid] = planErrorMessage(err)
  } finally {
    opening.delete(sid)
  }
  return lists[sid]
}
const counts = computed(() => Object.fromEntries(Object.entries(lists).map(([id, l]) => [id, l.channels.length])) as Record<string, number | undefined>)

// Add source, Manage sources and Sources & programme open as dialogs and sheets over the page.
const addOpen = ref(false)
const manageAt = ref<string | null>(null) // a source id, '' for the list, null closed
const sheetFor = ref<string | null>(null)
async function reloadSources() {
  try {
    sources.value = await api.netcast.sources()
  } catch {
    return
  }
  const s = scope.value
  sameAsked = false // the sources changed: which channels are the same may have
  same.value = null
  if (s.kind === 'source' && !openable.value.some((o) => o.id === s.sid)) go({ kind: 'all' })
  else void ensureLoaded()
  if (scope.value.kind === 'all' || scope.value.kind === 'fav') void ensureSame()
}
function openFromManage(sid: string) {
  manageAt.value = null
  go({ kind: 'source', sid })
}

// --- view: list, tiles or programme -------------------------------------------------

function readView(): ViewChoice | null {
  try {
    const v = localStorage.getItem(MODE_KEY)
    return isViewChoice(v) ? v : null
  } catch {
    return null
  }
}
const chosenView = ref<ViewChoice | null>(readView())
const view = computed<ViewChoice>(() => chosenView.value ?? 'tiles')
const programme = computed(() => view.value === 'programme')
// The windowed list lays out as tiles or lines; the programme grid takes the room of both.
const mode = computed<ViewMode>(() => effectiveMode(view.value === 'list' ? 'list' : view.value === 'tiles' ? 'tiles' : null))
function chooseView(v: ViewChoice) {
  chosenView.value = v
  if (v === 'programme') {
    selecting.value = false
    ticked.clear()
  }
  try {
    localStorage.setItem(MODE_KEY, v)
  } catch {
    /* without storage the choice only lasts for this visit */
  }
}

// The Programme view (§2): a folder's grid, or the grid of a source or group
// of up to about 200 channels; anything else says to make a folder.
const programmeKind = computed(() => {
  const s = scope.value
  return programmeFor(s.kind, s.kind === 'fav' && s.folder !== undefined && s.folder > 0, filtered.value.length)
})
const programmeFolder = computed(() => programme.value && programmeKind.value === 'folder')
// The folder's own grid is drawn by the favourites view; here "big" is the message.
const programmeNote = computed<'big' | null>(() => (programme.value && programmeKind.value === 'big' ? 'big' : null))
const programmeChannels = computed(() => (programme.value && programmeKind.value === 'channels' ? filtered.value.map((r) => ({ token: r.token, id: r.c.id, name: r.c.name })) : null))
const programmeKey = computed(() => `${scopeLabel.value}|${query.value.trim()}|${filtered.value.length}`)

// --- windowing ------------------------------------------------------------------------

const scroller = ref<HTMLElement | null>(null)
const searchEl = ref<HTMLInputElement | null>(null)
const width = ref(900)
const viewport = ref(520)
const scrollTop = ref(0)
const cols = computed(() => (mode.value === 'tiles' ? columnsFor(width.value) : 1))
const lineH = computed(() => (mode.value === 'tiles' ? TILE_LINE + GAP : LIST_LINE))
const lines = computed(() => {
  const out: NetcastRow[][] = []
  for (let i = 0; i < filtered.value.length; i += cols.value) out.push(filtered.value.slice(i, i + cols.value))
  return out
})
const range = computed(() => windowRange(scrollTop.value, viewport.value, lineH.value, lines.value.length))
const visibleLines = computed(() => lines.value.slice(range.value.start, range.value.end))
// Only what is on screen (and a little around it) is asked for in the guide.
const shown = computed(() => visibleLines.value.flat())

function measure() {
  const e = scroller.value
  if (!e) return
  width.value = e.clientWidth
  viewport.value = e.clientHeight
  scrollTop.value = e.scrollTop
}
function onScroll() {
  if (scroller.value) scrollTop.value = scroller.value.scrollTop
}
let observer: ResizeObserver | undefined
watch(scroller, (el, old) => {
  if (old) observer?.disconnect()
  if (el) {
    measure()
    if (typeof ResizeObserver !== 'undefined') {
      observer = new ResizeObserver(measure)
      observer.observe(el)
    }
  }
})
// --- the A–Z strip ----------------------------------------------------------------------

const starts = computed(() => (searching.value || forYou.value ? new Map<string, number>() : letterStarts(filtered.value.map((r) => r.c.name))))
// Not worth its room for a short list.
const showStrip = computed(() => starts.value.size > 1 && filtered.value.length >= STRIP_MIN)
function jumpTo(letter: string) {
  const i = starts.value.get(letter)
  if (i === undefined) return
  cursor.value = i
  const line = Math.floor(i / cols.value)
  if (scroller.value) {
    scroller.value.scrollTop = line * lineH.value
    scrollTop.value = scroller.value.scrollTop
  }
  void focusCursor()
}

// --- a source's groups as chips, and the link of what is shown to its bouquet -------------
const groupChips = computed(() => {
  const s = scope.value
  if (s.kind !== 'source') return []
  const o = openable.value.find((x) => x.id === s.sid)
  const l = lists[s.sid]
  return o && l ? groupsOf(l, o, s.group).map((g) => ({ name: g.name, count: g.count })) : []
})
function pickGroup(g: string | undefined) {
  const s = scope.value
  if (s.kind === 'source') go(g === undefined ? { kind: 'source', sid: s.sid } : { kind: 'source', sid: s.sid, group: g })
}
// A bouquet made from the whole source or from this group is linked to it.
const scopeSource = computed(() => {
  const s = scope.value
  if (s.kind !== 'source') return null
  const o = openable.value.find((x) => x.id === s.sid)
  return o && s.group !== '' ? { provider: o.ref ?? `netcast:${o.id}`, group: s.group } : null // a group with no name cannot be told from the whole source
})

// --- the detail panel ---------------------------------------------------------------------
const detail = ref<NetcastRow | null>(null)
const watchOnOpen = ref(false) // the sheet opened from ⋯ → Watch here starts the player
function openDetail(r: NetcastRow) {
  watchOnOpen.value = false
  detail.value = r
}

// --- the keyboard ------------------------------------------------------------------------

const cursor = ref(0)
async function focusCursor() {
  const e = scroller.value
  if (!e) return
  const line = Math.floor(cursor.value / cols.value)
  e.scrollTop = scrollFor(line, lineH.value, e.scrollTop, e.clientHeight)
  scrollTop.value = e.scrollTop
  await nextTick()
  e.querySelector<HTMLElement>(`[data-idx="${cursor.value}"] button`)?.focus()
}
function onKeydown(ev: KeyboardEvent) {
  if (ev.metaKey || ev.ctrlKey || ev.altKey) return
  // `i` opens the detail panel of the channel under the cursor.
  if (ev.key === 'i' && filtered.value[cursor.value]) {
    ev.preventDefault()
    openDetail(filtered.value[cursor.value])
    return
  }
  const rtl = document.documentElement.dir === 'rtl'
  const page = Math.max(1, Math.floor(viewport.value / lineH.value) - 1)
  const at = moveCursor(ev.key, cursor.value, filtered.value.length, cols.value, rtl, page)
  if (at === null) return
  ev.preventDefault()
  cursor.value = at
  void focusCursor()
}
function focusList() {
  cursor.value = 0
  void focusCursor()
}
// `/` searches, as it does everywhere; here it reaches this screen's own field.
function onGlobalKey(ev: KeyboardEvent) {
  if (ev.key !== '/' || ev.metaKey || ev.ctrlKey || ev.altKey) return
  const el = ev.target as HTMLElement | null
  if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || el.isContentEditable)) return
  if (!searchEl.value) return
  ev.preventDefault()
  ev.stopPropagation()
  searchEl.value.focus()
  searchEl.value.select()
}

// --- what the profile keeps: favourites, folders, hidden, last played ---------------------
// Kept per profile and box on DreamHub; a channel is its provider and its
// identity there (`ref`), since the number of a channel changes from one read
// of a list to the next.

const lib = reactive({ folders: [] as IptvFolder[], favourites: [] as IptvFavourite[], recent: [] as IptvPlay[], hidden: [] as IptvHidden[], adultAllowed: false })

async function loadLibrary() {
  try {
    const res = await api.netcast.library()
    lib.folders = res.folders
    lib.favourites = res.favourites
    lib.recent = res.recent
    lib.hidden = res.hidden
    lib.adultAllowed = res.adultAllowed
  } catch {
    /* without it the screen just has no favourites to show */
  }
}
const favIndex = computed(() => new Map(lib.favourites.map((f) => [channelKey(f.provider, f.channel), f])))
const favOfRow = (r: NetcastRow) => favIndex.value.get(channelKey(r.provider, refOf(r))) ?? favIndex.value.get(channelKey(r.provider, nameRef(r.c.name)))
const favouriteOf = (r: NetcastRow) => favOfRow(r) !== undefined
const folderOf = (r: NetcastRow) => favOfRow(r)?.folderId ?? 0
const hiddenChannels = computed(() => new Set(lib.hidden.filter((h) => h.kind === 'channel').map((h) => channelKey(h.provider, h.key))))
const hiddenGroups = computed(() => new Set(lib.hidden.filter((h) => h.kind === 'group').map((h) => channelKey(h.provider, h.key))))

// Adult groups: the backend only gives them to a profile that may see them,
// and even then they stay out of sight until asked for.
function readAdult(): boolean {
  try {
    return localStorage.getItem(ADULT_KEY) === '1'
  } catch {
    return false
  }
}
const showAdult = ref(readAdult())
const anyAdult = computed(() => Object.values(lists).some((l) => l.channels.some((c) => c.adult)))
function setShowAdult(on: boolean) {
  showAdult.value = on
  try {
    localStorage.setItem(ADULT_KEY, on ? '1' : '0')
  } catch {
    /* only for this visit */
  }
}
const shownRow = (r: NetcastRow) => showAdult.value || !r.c.adult
const isHidden = (r: NetcastRow) => hiddenChannels.value.has(channelKey(r.provider, refOf(r))) || hiddenGroups.value.has(channelKey(r.provider, r.c.group ?? ''))
// What "All", a provider and a search browse: not hidden, not adult unless asked for.
const browsable = computed(() => allRows.value.filter((r) => shownRow(r) && !isHidden(r)))

const favEntries = computed(() => lib.favourites.map((f) => ({ f, row: rowIndex.value.get(channelKey(f.provider, f.channel)) })))
const favRows = computed(() => favEntries.value.flatMap((e) => (e.row && shownRow(e.row) ? [e.row] : [])))
const favByName = computed(() => [...favRows.value].sort(byName))
// A favourite whose provider was read and no longer has the channel.
const providerLoaded = (provider: string) => lists[provider.startsWith('netcast:') ? provider.slice(8) : provider] !== undefined
const missing = computed(() => favEntries.value.filter((e) => !e.row && providerLoaded(e.f.provider)).map((e) => e.f))
const recentRows = computed(() =>
  lib.recent.flatMap((p) => {
    const r = rowIndex.value.get(channelKey(p.provider, p.channel))
    return r && shownRow(r) && !isHidden(r) ? [r] : []
  }),
)
const recentOf = (r: NetcastRow) => lib.recent.find((p) => channelKey(p.provider, p.channel) === channelKey(r.provider, refOf(r)) || channelKey(p.provider, p.channel) === channelKey(r.provider, nameRef(r.c.name)))

// The favourites by folder, "No folder" first, for the favourites view.
const sections = computed(() => {
  const s = scope.value
  const all = sectionsOf(
    lib.folders,
    favEntries.value.flatMap((e) => (e.row && shownRow(e.row) ? [{ folderId: e.f.folderId, item: e.row }] : [])),
  )
  return s.kind === 'fav' && s.folder !== undefined ? all.filter((x) => x.id === s.folder) : all
})

// A migrated favourite knows only the channel's name; the first time the real
// channel is seen it gets its identity.
const rekeyAsked = new Set<string>()
watch([allRows, () => lib.favourites], () => {
  for (const f of lib.favourites) {
    if (!f.channel.startsWith('name:') || rekeyAsked.has(channelKey(f.provider, f.channel))) continue
    const row = rowIndex.value.get(channelKey(f.provider, f.channel))
    if (!row?.c.ref) continue
    rekeyAsked.add(channelKey(f.provider, f.channel))
    const old = f.channel
    api.netcast
      .rekey(f.provider, old.slice(5), row.c.ref)
      .then(() => {
        const mine = lib.favourites.find((x) => x.provider === f.provider && x.channel === old)
        if (mine) mine.channel = row.c.ref!
      })
      .catch(() => undefined)
  }
})

function say(err: unknown) {
  error.value = err instanceof ApiError && err.code === 'iptv_folder_exists' ? t('iptv.channels.folderExists') : err instanceof ApiError && err.code === 'iptv_folder_name' ? t('iptv.channels.folderNameBad') : planErrorMessage(err)
}
// A change is shown at once; on a refusal the server's truth is read again.
async function change(fn: () => Promise<unknown>) {
  error.value = ''
  try {
    await fn()
  } catch (err) {
    say(err)
    await loadLibrary()
  }
}
async function toggleFavourite(r: NetcastRow) {
  const was = favOfRow(r)
  if (was) {
    lib.favourites = lib.favourites.filter((f) => f !== was)
    await change(() => api.netcast.star(was.provider, was.channel, was.name, false))
  } else {
    lib.favourites = [...lib.favourites, { provider: r.provider, channel: refOf(r), name: r.c.name, folderId: 0 }]
    await change(() => api.netcast.star(r.provider, refOf(r), r.c.name, true))
    offerFolder(r)
  }
}

// HTML5 drag and drop does not exist on a touch screen: say what works there.
const coarsePointer = typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(pointer: coarse)').matches

// --- selecting several channels, to file them in one go ----------------------------------

const selecting = ref(false)
// "Let the assistant look": the ticked channels the sheet looks at.
const looking = ref<{ provider: string; channel: string }[] | null>(null)
const ticked = reactive(new Set<string>())
const pickBusy = ref(false)
const pickError = ref('')
function toggleSelecting() {
  selecting.value = !selecting.value
  ticked.clear()
  pickError.value = ''
}
// A click on a channel plays it, or in the selection mode ticks it.
function activate(r: NetcastRow) {
  if (!selecting.value) return play(r)
  if (ticked.has(r.key)) ticked.delete(r.key)
  else ticked.add(r.key)
}
const pickedRows = () => allRows.value.filter((r) => ticked.has(r.key))
async function fileMany(folderId: number) {
  const rows = pickedRows()
  if (rows.length === 0) return
  pickBusy.value = true
  pickError.value = ''
  try {
    for (const r of rows) {
      const was = favOfRow(r)
      await (was ? api.netcast.moveToFolder(was.provider, was.channel, folderId) : api.netcast.star(r.provider, refOf(r), r.c.name, true, folderId))
    }
    ticked.clear()
  } catch (err) {
    pickError.value = planErrorMessage(err)
  } finally {
    pickBusy.value = false
    await loadLibrary()
  }
}
async function fileManyNew(name: string) {
  pickError.value = ''
  try {
    const f = await api.netcast.createFolder(name)
    lib.folders = [...lib.folders, f]
    await fileMany(f.id)
  } catch (err) {
    pickError.value = err instanceof ApiError && err.code === 'iptv_folder_exists' ? t('iptv.channels.folderExists') : err instanceof ApiError && err.code === 'iptv_folder_name' ? t('iptv.channels.folderNameBad') : planErrorMessage(err)
  }
}

// The first star of a visit offers the folders in the same gesture, once.
const starNote = ref<{ row: NetcastRow } | null>(null)
const starNoteError = ref('')
let starNoteShown = false
function offerFolder(r: NetcastRow) {
  if (starNoteShown) return
  starNoteShown = true
  starNoteError.value = ''
  starNote.value = { row: r }
}
async function starNoteFolder(folderId: number) {
  const n = starNote.value
  if (!n) return
  starNote.value = null
  await fileInto(n.row, folderId)
}
async function starNoteCreate(name: string) {
  const n = starNote.value
  if (!n) return
  try {
    const f = await api.netcast.createFolder(name)
    lib.folders = [...lib.folders, f]
    starNote.value = null
    await fileInto(n.row, f.id)
  } catch (err) {
    starNoteError.value = err instanceof ApiError && err.code === 'iptv_folder_exists' ? t('iptv.channels.folderExists') : err instanceof ApiError && err.code === 'iptv_folder_name' ? t('iptv.channels.folderNameBad') : planErrorMessage(err)
  }
}
// File a channel into a folder; a channel that is no favourite becomes one.
async function fileInto(r: NetcastRow, folderId: number) {
  const was = favOfRow(r)
  await change(() => (was ? api.netcast.moveToFolder(was.provider, was.channel, folderId) : api.netcast.star(r.provider, refOf(r), r.c.name, true, folderId)))
  await loadLibrary()
}

// --- the menu of a channel, folders, dragging --------------------------------------------

const menu = ref<{ row: NetcastRow; anchor: HTMLElement } | null>(null)
const menuError = ref('')
function openMenu(row: NetcastRow, anchor: HTMLElement) {
  menuError.value = ''
  menu.value = { row, anchor }
}
function menuWatch() {
  const m = menu.value
  menu.value = null
  if (!m) return
  watchOnOpen.value = true
  detail.value = m.row
}
function menuBouquet() {
  const m = menu.value
  closeMenu()
  if (m) void selectionToBouquet([m.row])
}
function closeMenu() {
  const m = menu.value
  menu.value = null
  void nextTick(() => m?.anchor.isConnected && m.anchor.focus())
}
async function menuFolder(folderId: number) {
  const m = menu.value
  if (!m) return
  closeMenu()
  await fileInto(m.row, folderId)
}
async function menuCreate(name: string) {
  const m = menu.value
  if (!m) return
  try {
    const f = await api.netcast.createFolder(name)
    lib.folders = [...lib.folders, f]
    closeMenu()
    await fileInto(m.row, f.id)
  } catch (err) {
    menuError.value = err instanceof ApiError && err.code === 'iptv_folder_exists' ? t('iptv.channels.folderExists') : err instanceof ApiError && err.code === 'iptv_folder_name' ? t('iptv.channels.folderNameBad') : planErrorMessage(err)
  }
}
async function hideItem(kind: 'channel' | 'group', provider: string, key: string, name: string, hidden: boolean) {
  const others = lib.hidden.filter((h) => !(h.kind === kind && h.provider === provider && h.key === key))
  lib.hidden = hidden ? [...others, { kind, provider, key, name }] : others
  await change(() => api.netcast.hide(kind, provider, key, name, hidden))
}
// "Hide this channel" in the channel sheet: the same as in the row's menu.
async function hideFromSheet(r: NetcastRow) {
  detail.value = null
  await hideItem('channel', r.provider, refOf(r), r.c.name, true)
}
async function menuHide(group: boolean) {
  const m = menu.value
  if (!m) return
  closeMenu()
  const r = m.row
  if (group) {
    const s = scope.value
    if (s.kind === 'source' && s.group === (r.c.group ?? '')) go({ kind: 'source', sid: s.sid }) // its chip is gone with it
    await hideItem('group', r.provider, r.c.group ?? '', r.c.group ?? '', true)
  }
  else await hideItem('channel', r.provider, refOf(r), r.c.name, true)
}
const providerName = (provider: string) => openable.value.find((o) => (o.ref ?? `netcast:${o.id}`) === provider)?.name ?? provider

// Folders: made, renamed, put in order, deleted (their channels stay favourites).
const newFolderName = ref('')
const renaming = ref<{ id: number; name: string } | null>(null)
const deleting = ref(0)
const folderMenu = ref(0) // the folder whose ⋯ menu is open
async function createFolder() {
  const name = newFolderName.value.trim()
  if (!name) return
  await change(async () => {
    lib.folders = [...lib.folders, await api.netcast.createFolder(name)]
    newFolderName.value = ''
  })
}
async function renameFolder() {
  const r = renaming.value
  if (!r) return
  renaming.value = null
  const f = lib.folders.find((x) => x.id === r.id)
  if (!f || f.name === r.name.trim()) return
  await change(() => api.netcast.renameFolder(r.id, r.name))
  await loadLibrary()
}
async function moveFolder(id: number, by: number) {
  const ids = lib.folders.map((f) => f.id)
  const i = ids.indexOf(id)
  const j = i + by
  if (i < 0 || j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j], ids[i]]
  lib.folders = ids.map((x) => lib.folders.find((f) => f.id === x)!)
  await change(() => api.netcast.orderFolders(ids))
}
async function deleteFolder(id: number) {
  deleting.value = 0
  const s = scope.value
  if (s.kind === 'fav' && s.folder === id) go({ kind: 'fav' })
  await change(() => api.netcast.deleteFolder(id))
  await loadLibrary()
}

// Dragging a channel onto a folder (or onto "Favourites" for no folder).
const dragRow = ref<NetcastRow | null>(null)
const dropOver = ref<number | null>(null)
function onDrag(r: NetcastRow, ev: DragEvent) {
  dragRow.value = r
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', r.c.name)
  }
}
function allowDrop(ev: DragEvent, folderId: number) {
  if (!dragRow.value) return
  ev.preventDefault()
  dropOver.value = folderId
}
async function dropOn(folderId: number, ev: DragEvent) {
  ev.preventDefault()
  const r = dragRow.value
  dragRow.value = null
  dropOver.value = null
  if (r) await fileInto(r, folderId)
}

// A favourite the provider no longer has: the same name at another provider can take its place.
function replacementFor(f: IptvFavourite): NetcastRow | undefined {
  const key = sortKey(f.name)
  return allRows.value.find((r) => r.provider !== f.provider && sortKey(r.c.name) === key)
}
async function replace(f: IptvFavourite, r: NetcastRow) {
  await change(async () => {
    await api.netcast.star(r.provider, refOf(r), r.c.name, true, f.folderId)
    await api.netcast.star(f.provider, f.channel, f.name, false)
  })
  await loadLibrary()
}
async function dropMissing(f: IptvFavourite) {
  lib.favourites = lib.favourites.filter((x) => x !== f)
  await change(() => api.netcast.star(f.provider, f.channel, f.name, false))
}

// --- the guide: now and next, for the channels in view -----------------------------------

const guide = reactive<Record<string, NetcastNowNext>>({})
let guideTimer: ReturnType<typeof setTimeout> | undefined
let guideRun = 0
// What is asked for: the lines in view, or the shelves of the start view.
const wanted = computed(() => (forYou.value ? [...favByName.value.slice(0, SHELF), ...recentRows.value.slice(0, RECENT_SHOWN)] : favView.value ? favRows.value.slice(0, 400) : shown.value))

async function refreshGuide(retries = 0) {
  clearTimeout(guideTimer)
  const run = ++guideRun
  const bySource = new Map<string, NetcastRow[]>()
  for (const r of wanted.value) {
    if (r.c.radio) continue // a station names its song instead (radio titles below)
    if (!bySource.has(r.sid)) bySource.set(r.sid, [])
    bySource.get(r.sid)!.push(r)
  }
  let again = false
  await Promise.all(
    [...bySource.values()].map(async (rs) => {
      const seen = new Set<number>()
      const unique = rs.filter((r) => !seen.has(r.c.id) && seen.add(r.c.id))
      for (let i = 0; i < unique.length; i += 400) {
        const part = unique.slice(i, i + 400)
        try {
          const res = await api.netcast.guide(part[0].token, part.map((r) => r.c.id))
          if (run !== guideRun) return
          for (const r of part) {
            const g = res.programmes[String(r.c.id)]
            if (g) guide[r.key] = g
          }
          if (res.loading) again = true
        } catch (err) {
          /* the guide is a bonus: a failed call only leaves tiles without it,
             but a list that was let go is read again, and the next round asks */
          if (isGone(err)) {
            void reopen(part[0].sid)
            again = true
          }
        }
      }
    }),
  )
  if (run !== guideRun) return
  const wait = again && retries < 30 ? GUIDE_RETRY_MS : GUIDE_REFRESH_MS
  guideTimer = setTimeout(() => void refreshGuide(again ? retries + 1 : 0), wait)
}
// --- radio titles: the song a station plays now, for the stations in view ---------------
// Asked only for the tiles and lines in view and again every 45 seconds; a
// station whose stream names nothing simply has no title.
const RADIO_REFRESH_MS = 45000
const RADIO_PER_CALL = 24
const radioTitle = reactive<Record<string, string>>({})
let radioTimer: ReturnType<typeof setTimeout> | undefined
let radioRun = 0
async function refreshRadio() {
  clearTimeout(radioTimer)
  const run = ++radioRun
  const byToken = new Map<string, NetcastRow[]>()
  for (const r of wanted.value) {
    if (!r.c.radio) continue
    if (!byToken.has(r.token)) byToken.set(r.token, [])
    byToken.get(r.token)!.push(r)
  }
  if (byToken.size === 0) return
  await Promise.all(
    [...byToken.entries()].map(async ([token, rows]) => {
      for (let i = 0; i < rows.length; i += RADIO_PER_CALL) {
        const part = rows.slice(i, i + RADIO_PER_CALL)
        try {
          const res = await api.netcast.radioTitles(token, part.map((r) => r.c.id))
          if (run !== radioRun) return
          const named = new Map(res.titles.map((x) => [x.id, x.title]))
          for (const r of part) {
            const title = named.get(r.c.id)
            if (title) radioTitle[r.key] = title
            else delete radioTitle[r.key]
          }
        } catch {
          /* the title is a bonus: a failed look leaves the tile as it is */
        }
      }
    }),
  )
  if (run === radioRun) radioTimer = setTimeout(() => void refreshRadio(), RADIO_REFRESH_MS)
}
let debounce: ReturnType<typeof setTimeout> | undefined
watch(
  () => wanted.value.map((r) => r.key).join('|'),
  () => {
    clearTimeout(debounce)
    debounce = setTimeout(() => {
      void refreshGuide()
      void refreshRadio()
    }, 300)
  },
)

// --- playing --------------------------------------------------------------------------------

const current = ref<NetcastRow | null>(null)
const starting = ref('')

// Which of a channel's streams (Vavoo keeps several, and not every one plays on
// the box) was picked: the profile's, kept when it plays.
const picked = reactive<Record<string, number>>({}) // asked for, not played yet
const variantOf = (r: NetcastRow) => picked[r.key] ?? recentOf(r)?.variant ?? 0
function nextVariant(r: NetcastRow) {
  const n = r.c.variants?.length ?? 0
  if (n < 2) return
  picked[r.key] = (variantOf(r) + 1) % n
  void play(r)
}

async function play(r: NetcastRow, retried = false) {
  if (!canControl.value || (starting.value && !retried)) return
  starting.value = r.key
  error.value = ''
  try {
    const several = r.c.variants && r.c.variants.length > 1
    const variant = several ? variantOf(r) : undefined
    let res
    try {
      res = await api.netcast.play(r.token, r.c.id, variant)
    } catch (err) {
      // the list was let go: read it again and find the channel by identity
      if (retried || !isGone(err)) throw err
      const l = await reopen(r.sid)
      const c = l?.channels.find((x) => (x.ref ?? nameRef(x.name)) === refOf(r))
      if (!l || !c) throw err
      return await play({ ...r, key: `${r.sid}:${c.id}`, token: l.token, c }, true)
    }
    current.value = r
    const done = { provider: r.provider, channel: refOf(r), name: r.c.name, playedAt: new Date().toISOString(), ...(several ? { variant } : {}) }
    lib.recent = [done, ...lib.recent.filter((p) => !(p.provider === done.provider && p.channel === done.channel))].slice(0, RECENT_SHOWN)
    if (res.warning === 'vavoo_proxy') error.value = t('netcast.proxyWarning')
  } catch (err) {
    error.value = err instanceof ApiError && err.code === 'iptv_session_gone' ? t('netcast.gone') : planErrorMessage(err)
  } finally {
    starting.value = ''
    delete picked[r.key]
  }
}

// The channel before or after the playing one, in the list it was picked from.
function step(by: number) {
  const cur = current.value
  if (!cur) return
  const list = forYou.value || hiddenView.value ? allRows.value.filter((r) => r.sid === cur.sid).sort(byName) : filtered.value
  const i = list.findIndex((r) => r.key === cur.key)
  const base = i < 0 ? allRows.value.filter((r) => r.sid === cur.sid).sort(byName) : list
  const at = i < 0 ? base.findIndex((r) => r.key === cur.key) : i
  if (base.length === 0) return
  void play(base[(at + by + base.length) % base.length])
}

// A folder becomes a bouquet: its channels go to the Make a bouquet panel as a
// list, where the plan, the preview and the confirmation are as for any list.
// The folder stays DreamHub's own; the bouquet on the box stays the truth.
const gridFolder = ref(0)
const folderBusy = ref(0)
const folderNote = ref('')
const folderNoteFor = ref(0)
// Makes sure the lists of these providers are open on the box, as new reads: a
// list the backend let go (it keeps a few per profile, and not for ever) would
// otherwise leave a folder's favourites out as "missing".
async function reopenProviders(refs: string[]): Promise<boolean> {
  const wanted = openable.value.filter((s) => refs.includes(s.ref ?? `netcast:${s.id}`))
  await Promise.all(
    wanted.map(async (s) => {
      try {
        lists[s.id] = await api.netcast.read(s.id)
      } catch {
        /* it stays missing, and the page says so */
      }
    }),
  )
  return wanted.length > 0
}

// Opens "Make a bouquet…" for whatever list `read` gives: a folder, a selection, one channel, a source or a group.
// A source that is not open is opened first, once; a list with nothing in it says why instead of opening.
async function openBouquet(name: string, read: () => Promise<IptvFolderList>, say: (message: string) => void): Promise<boolean> {
  let l = await read()
  if (l.missing.length > 0 && (await reopenProviders(l.missingProviders ?? []))) l = await read()
  if (l.channels.length === 0) {
    say((l.held ?? 0) > 0 && l.missing.length === 0 ? t('iptv.channels.folderBouquetAdult') : t('iptv.channels.folderBouquetNone'))
    return false
  }
  // The panel needs the box's bouquets (to check the name against) and whether they can be edited.
  const b = await api.channels.bouquets()
  bouquetPanel.value = { list: l, name, bouquets: b.bouquets, editor: b.editor, read, say }
  return true
}
async function folderToBouquet(id: number) {
  folderBusy.value = id
  folderNote.value = ''
  folderNoteFor.value = id
  const say = (m: string) => (folderNote.value = m)
  try {
    await openBouquet(lib.folders.find((f) => f.id === id)?.name ?? '', () => api.netcast.folderList(id), say)
  } catch (err) {
    say(planErrorMessage(err))
  } finally {
    folderBusy.value = 0
  }
}
// Several ticked channels, or one: a list of their own, the same panel.
async function selectionToBouquet(rows: NetcastRow[]) {
  if (rows.length === 0) return
  pickError.value = error.value = ''
  const say = (m: string) => (error.value = m)
  const items = rows.map((r) => ({ provider: r.provider, channel: refOf(r), name: r.c.name }))
  try {
    await openBouquet(rows.length === 1 ? rows[0].c.name : t('iptv.bouquetPanel.selection'), () => api.netcast.pickList({ items }), say)
  } catch (err) {
    say(planErrorMessage(err))
  }
}
// A whole source, or one of its groups.
async function sourceToBouquet(sid: string, group?: string) {
  const o = openable.value.find((x) => x.id === sid)
  if (!o) return
  error.value = ''
  const say = (m: string) => (error.value = m)
  const body = { provider: o.ref ?? `netcast:${o.id}`, group, name: group || o.name }
  try {
    await openBouquet(body.name, () => api.netcast.pickList(body), say)
  } catch (err) {
    say(planErrorMessage(err))
  }
}
// "Make a bouquet…" works on this page, in a panel (a list from an address or a file is added as a source first).
const bouquetPanel = ref<{
  list: IptvFolderList
  name: string
  bouquets: ChannelBouquet[]
  editor: boolean
  read: () => Promise<IptvFolderList>
  say: (message: string) => void
} | null>(null)
async function rereadForPanel() {
  const p = bouquetPanel.value
  if (!p) return
  bouquetPanel.value = null
  try {
    await openBouquet(p.name, p.read, p.say)
  } catch (err) {
    p.say(planErrorMessage(err))
  }
}
// The bouquet was written: the folder's note about it is read again.
const linkVersion = ref(0)

// "Change order" of a folder: the profile's own order, which a bouquet made from the folder follows.
const ordering = ref(0)
const orderItems = (sec: { items: NetcastRow[] }): OrderItem[] => sec.items.map((r) => ({ provider: r.provider, channel: refOf(r), name: r.c.name, source: r.source, number: r.c.number }))

// --- start ----------------------------------------------------------------------------------

let tick: ReturnType<typeof setInterval> | undefined
onMounted(async () => {
  window.addEventListener('keydown', onGlobalKey, true)
  tick = setInterval(() => (nowSec.value = Date.now() / 1000), 30000)
  void loadLibrary()
  try {
    sources.value = await api.netcast.sources()
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
  const asked = scopeFromRoute()
  if (asked) scope.value = asked
  else if (searching.value) scope.value = { kind: 'all' }
  void ensureLoaded()
  void openFromLink()
})

// An old link (/iptv?tab=guide, ?tab=providers) lands here as ?open=: the
// sheet or dialog that took the tab's place opens over the page, and the
// address loses the word again so a reload does not reopen it.
async function openFromLink() {
  const want = route.query.open
  if (typeof want !== 'string') return
  const { open: _open, ...rest } = route.query
  void _open
  await router.replace({ query: rest })
  if (want === 'sources') sheetFor.value = ''
  else if (canManage.value && want === 'manage') manageAt.value = ''
  else if (canManage.value && want === 'add') addOpen.value = true
}
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKey, true)
  observer?.disconnect()
  clearInterval(tick)
  clearTimeout(guideTimer)
  clearTimeout(debounce)
  clearTimeout(radioTimer)
  guideRun++
  radioRun++
})
</script>

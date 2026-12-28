# -*- coding: utf-8 -*-
# The scalar state of one Library visit (F1, R3-B2): the folder screen and the grid are two screens of one tab row, and a swap between them
# must not lose the folder the person stood in. The state travels in the descriptor of the swap (`visit`), so it lives exactly as long as the
# visit: a fresh entry from the bar, a search, a link or leaving the plugin never carries one. Scalars only (location, path, sort, the folders
# came in through, the key of the row under the cursor): no models, no pictures, no pages held.
from __future__ import print_function

from . import folders


def capture(page):
    """What a folder screen leaves behind when the person swaps to the grid; None when it has nothing worth keeping."""
    try:
        cur = page.list.current()
        key = folders._entry_key(cur.data) if cur is not None else None
        pending = page._want or (page._anchor or {}).get("key")  # a row still being searched for is the one to come back to, not the placeholder (N-04)
        key = pending or key
        return {"loc": page.loc, "path": page.path, "sort": page.sort, "key": key, "stack": [tuple(x) for x in page._stack]}
    except Exception:
        return None


def start(page, state):
    """Opens a folder screen in the folder a visit left: the same location and path, the same sort, the same way back up, the cursor on
    the row it stood on (the controller finds it, bounded). Without a usable state this is the plain `page.start()`."""
    if not isinstance(state, dict):
        return page.start()
    if state.get("sort") in [x for x, _ in folders.SORTS]:
        page.sort = state["sort"]  # the list of locations has no location, but the visit's sort still counts
    if state.get("loc") is None:
        return page.start(want=state.get("key"))
    page.state = None
    page.loc, page.path = state["loc"], state.get("path") or u""
    if state.get("sort") in [s for s, _ in folders.SORTS]:
        page.sort = state["sort"]
    page._stack = [tuple(x) for x in state.get("stack") or [] if isinstance(x, (list, tuple)) and len(x) == 3]
    page._anchors = [None] * len(page._stack)  # one slot per restored frame: a missing anchor is a search by key, and the slots stay in step with the stack (N-03)
    page._fetch_top(want=state.get("key"))

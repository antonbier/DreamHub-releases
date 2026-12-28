// The box's own web interface (WebControl, port 80) as a link: the box's
// LAN address when DreamHub is opened through a reverse proxy (lib/boxWeb.ts).
// The address comes from /api/v1/health, read once.
import { ref } from 'vue'
import { api } from '@/api/client'
import { boxWebUrl } from '@/lib/boxWeb'
import { useBoxesStore } from '@/stores/boxes'

const lanAddress = ref('')
let asked = false

export function useBoxWeb() {
  const boxes = useBoxesStore()
  if (!asked) {
    asked = true
    api.health().then((h) => (lanAddress.value = h.lanAddress ?? '')).catch(() => (asked = false))
  }
  // Call it inside a computed: it reads the reactive box and address.
  return (path: string) => boxWebUrl(boxes.active, window.location.hostname, path, lanAddress.value)
}

import { useI18n } from 'vue-i18n'

// A satellite as satellites.xml names it, else its position ("19.2° E");
// terrestrial and cable by word. One place for the service list, the finder
// and the satellites tab.
export function useSatelliteLabel() {
  const { t, n: formatNumber } = useI18n()
  return (key: string, name?: string): string => {
    if (name) return name
    if (key === 'T') return t('channels.services.terrestrial')
    if (key === 'C') return t('channels.services.cable')
    const tenths = Number(key)
    const deg = formatNumber(Math.abs(tenths) / 10, { minimumFractionDigits: 1, maximumFractionDigits: 1 })
    return `${deg}° ${t(tenths < 0 ? 'channels.services.west' : 'channels.services.east')}`
  }
}

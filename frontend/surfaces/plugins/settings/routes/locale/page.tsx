'use client';

import { CategoryPage, SETTINGS_CATEGORIES } from '../../src/settings-layout-shell';
import { LocaleRegionSection } from '../../src/category-sections';

const meta = SETTINGS_CATEGORIES.find((item) => item.shortId === 'locale')!;

export default function SettingsPage() {
  return <CategoryPage meta={meta} renderSection={(ctx) => <LocaleRegionSection ctx={ctx} />} />;
}

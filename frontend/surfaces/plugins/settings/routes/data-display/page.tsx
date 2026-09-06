'use client';

import { CategoryPage, SETTINGS_CATEGORIES } from '../../src/settings-layout-shell';
import { DataDisplaySection } from '../../src/category-sections';

const meta = SETTINGS_CATEGORIES.find((item) => item.shortId === 'data-display')!;

export default function SettingsPage() {
  return <CategoryPage meta={meta} renderSection={(ctx) => <DataDisplaySection ctx={ctx} />} />;
}

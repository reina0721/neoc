'use client';

import { CategoryPage, SETTINGS_CATEGORIES } from '../../src/settings-layout-shell';
import { ActionPreferencesSection } from '../../src/category-sections';

const meta = SETTINGS_CATEGORIES.find((item) => item.shortId === 'actions')!;

export default function SettingsPage() {
  return (
    <CategoryPage meta={meta} renderSection={(ctx) => <ActionPreferencesSection ctx={ctx} />} />
  );
}

'use client';

import { CategoryPage, SETTINGS_CATEGORIES } from '../../src/settings-layout-shell';
import { AppearanceSection } from '../../src/category-sections';

const meta = SETTINGS_CATEGORIES.find((item) => item.shortId === 'appearance')!;

export default function SettingsAppearancePage() {
  return <CategoryPage meta={meta} renderSection={(ctx) => <AppearanceSection ctx={ctx} />} />;
}

'use client';

import { CategoryPage, SETTINGS_CATEGORIES } from '../../src/settings-layout-shell';
import { NavigationSection } from '../../src/category-sections';

const meta = SETTINGS_CATEGORIES.find((item) => item.shortId === 'navigation')!;

export default function SettingsPage() {
  return <CategoryPage meta={meta} renderSection={(ctx) => <NavigationSection ctx={ctx} />} />;
}

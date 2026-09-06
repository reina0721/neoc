'use client';

import { CategoryPage, SETTINGS_CATEGORIES } from '../../src/settings-layout-shell';
import { AccessibilitySection } from '../../src/category-sections';

const meta = SETTINGS_CATEGORIES.find((item) => item.shortId === 'accessibility')!;

export default function SettingsPage() {
  return <CategoryPage meta={meta} renderSection={(ctx) => <AccessibilitySection ctx={ctx} />} />;
}

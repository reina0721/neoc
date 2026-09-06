import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

/** 清空偏好（community-go.shell），保证每次测试从默认开始。 */
async function resetPreferences(page: import('@playwright/test').Page) {
  await page.goto('/settings');
  await page.evaluate(() => window.localStorage.removeItem('community-go.shell'));
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
}

test('外观设置即时生效并持久化（主题/强调色/语言）', async ({ page }) => {
  await resetPreferences(page);
  const h1s = page.getByRole('heading', { level: 1 });
  await expect(h1s).toHaveCount(1);

  const themeGroup = page.getByRole('radiogroup', { name: '主题模式' });
  await expect(themeGroup.getByRole('radio', { name: /^跟随系统/ })).toBeChecked();
  // 切深色 → data-theme=dark
  await page
    .getByRole('radiogroup', { name: '主题模式' })
    .getByText('深色', { exact: true })
    .click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  // 切蓝色强调色 → data-accent=blue
  const accentGroup = page.getByRole('radiogroup', { name: '强调色' });
  await accentGroup.getByText('蓝色', { exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'blue');
  // 刷新后保持
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'blue');

  const accessibility = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze();
  expect(accessibility.violations).toEqual([]);
});

test('设置搜索定位（“动画”→ 外观动效；“删除”→ 操作偏好）与恢复默认', async ({ page }) => {
  await resetPreferences(page);
  // 搜索“动画”（同义词）→ 命中“动效偏好”，点结果（外观在顶部，已可见）。
  const search = page.getByRole('searchbox', { name: '搜索设置项' });
  await search.fill('动画');
  const motionResult = page.getByRole('button', { name: /动效偏好/ });
  await expect(motionResult).toHaveCount(1);
  await motionResult.click();
  await expect(page.getByRole('heading', { name: '外观' })).toBeVisible();

  // 搜索“删除”命中“删除前二次确认”（操作偏好，位于页面中部）→ 点击后应发生滚动。
  await search.fill('删除');
  const deleteResult = page.getByRole('button', { name: /删除前二次确认/ });
  await expect(deleteResult).toHaveCount(1);
  await deleteResult.click();
  await expect(page.getByRole('heading', { name: '操作偏好' }).first()).toBeVisible();
  const scrollY = await page.evaluate(() => window.scrollY);
  expect(scrollY).toBeGreaterThan(0);

  // 清空搜索恢复全部分类（外观/导航/... 标题都可见）。
  await search.fill('');
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(page.getByRole('heading', { name: '外观' }).first()).toBeVisible();
  await expect(page.getByRole('heading', { name: '快捷键' }).first()).toBeVisible();

  // 切换主题为深色后，用“恢复全部默认”确认弹窗重置回跟随系统。
  await page
    .getByRole('radiogroup', { name: '主题模式' })
    .getByText('深色', { exact: true })
    .click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.getByRole('button', { name: '恢复全部默认' }).click();
  await page.getByRole('button', { name: '恢复', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
});

test('语言与地区：切换 English 即时生效并持久化', async ({ page }) => {
  await resetPreferences(page);
  await page
    .getByRole('radiogroup', { name: '界面语言' })
    .getByText('English', { exact: true })
    .click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
});

test('深链定位：/settings?category=shortcuts&setting=enabled 直达快捷键分类', async ({ page }) => {
  await page.goto('/settings?category=shortcuts&setting=enabled');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  // 定位到快捷键分类区段（滚动后可见）。
  await expect(page.getByRole('heading', { name: '快捷键' }).first()).toBeVisible();
  const scrollY = await page.evaluate(() => window.scrollY);
  expect(scrollY).toBeGreaterThan(0);
});

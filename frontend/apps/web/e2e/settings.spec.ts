import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

/** 清空偏好（community-go.shell），保证每次测试从默认开始。 */
async function resetPreferences(page: import('@playwright/test').Page) {
  await page.goto('/settings');
  await page.evaluate(() => window.localStorage.removeItem('community-go.shell'));
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
}

test('外观设置独立页：主题/强调色即时生效并持久化', async ({ page }) => {
  await resetPreferences(page);
  await page.goto('/settings/appearance');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  const h1s = page.getByRole('heading', { level: 1 });
  await expect(h1s).toHaveCount(1);

  const themeGroup = page.getByRole('radiogroup', { name: '主题模式' });
  await expect(themeGroup.getByRole('radio', { name: /^跟随系统/ })).toBeChecked();
  await page
    .getByRole('radiogroup', { name: '主题模式' })
    .getByText('深色', { exact: true })
    .click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  const accentGroup = page.getByRole('radiogroup', { name: '强调色' });
  await accentGroup.getByText('蓝色', { exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'blue');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'blue');

  const accessibility = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze();
  expect(accessibility.violations).toEqual([]);
});

test('索引页：设置搜索跨目录命中并跳转对应分类页', async ({ page }) => {
  await resetPreferences(page);
  const search = page.getByRole('searchbox', { name: '搜索设置项' });
  await search.fill('动画');
  const motionResult = page.getByRole('link', { name: /动效偏好/ });
  await expect(motionResult).toHaveCount(1);
  await motionResult.click();
  await expect(page).toHaveURL(/\/settings\/appearance/);
  await expect(page.getByRole('radiogroup', { name: '动效偏好' })).toBeVisible();

  // 回到索引页搜索"删除"→ 命中 删除前二次确认（操作偏好）→ 跳 actions 页。
  await page.goto('/settings');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  const search2 = page.getByRole('searchbox', { name: '搜索设置项' });
  await search2.fill('删除');
  const deleteResult = page.getByRole('link', { name: /删除前二次确认/ });
  await expect(deleteResult).toHaveCount(1);
  await deleteResult.click();
  await expect(page).toHaveURL(/\/settings\/actions/);

  // 清空搜索恢复分类入口卡。
  await page.goto('/settings');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('设置');
});

test('索引页：恢复全部默认（确认弹窗）重置回默认', async ({ page }) => {
  await resetPreferences(page);
  await page.goto('/settings/appearance');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  await page
    .getByRole('radiogroup', { name: '主题模式' })
    .getByText('深色', { exact: true })
    .click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.goto('/settings');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  await page.getByRole('button', { name: '恢复全部默认' }).click();
  await page.getByRole('button', { name: '恢复', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
});

test('语言与地区独立页：切换 English 即时生效并持久化', async ({ page }) => {
  await resetPreferences(page);
  await page.goto('/settings/locale');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  await page
    .getByRole('radiogroup', { name: '界面语言' })
    .getByText('English', { exact: true })
    .click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
});

test('深链直达：/settings/shortcuts 打开快捷键分类页', async ({ page }) => {
  await page.goto('/settings/shortcuts');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  await expect(page.getByRole('switch', { name: '启用快捷键' })).toBeVisible();
  // 左导航快捷键项为 active。
  await expect(page.getByRole('link', { name: '快捷键', exact: true })).toHaveAttribute(
    'class',
    /bg-brand-soft/,
  );
});

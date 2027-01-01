//go:build siteimages

package ui

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
	"github.com/ShibuyaKosuke/macmerge/internal/folder"
)

// 紹介ページ（site/）の画面写真を撮る。ふだんのテストでは動かさない（site/make_images.sh から使う）。
// 比べるファイルは、説明のために作った架空のもの。

const shopOld = `<?php

/** カートの合計金額を計算する */
class CartTotal
{
    private const TAX_RATE = 0.08;

    public function calculate(Cart $cart): int
    {
        $total = 0;
        foreach ($cart->items as $item) {
            $total += $item->price * $item->count;
        }

        // 送料は全国一律
        $fee = 500;
        $tax = (int) floor($total * self::TAX_RATE);

        return $total + $tax + $fee;
    }
}
`

const shopNew = `<?php

/** カートの合計金額を計算する */
class CartTotal
{
    private const TAX_RATE = 0.10;
    private const FREE_FROM = 5000;

    public function calculate(Cart $cart): int
    {
        $total = 0;
        foreach ($cart->items as $item) {
            $total += $item->price * $item->quantity;
        }

        // 5,000円以上の注文は送料無料
        $fee = $total >= self::FREE_FROM ? 0 : 500;
        $tax = (int) floor($total * self::TAX_RATE);

        return $total + $tax + $fee;
    }
}
`

// lightTheme は、Mac の設定に関係なく、いつも明るい色で描く。
type lightTheme struct{ fyne.Theme }

func (t lightTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return t.Theme.Color(n, theme.VariantLight)
}

func siteApp(t *testing.T) fyne.App {
	t.Helper()
	app := test.NewTempApp(t)
	app.Settings().SetTheme(lightTheme{theme.DefaultTheme()})
	return app
}

func putDated(t *testing.T, path, text string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// shoot は w を 2 倍の細かさで PNG に描く。この描き方では、一覧の端で切れる行が外にはみ出すので、
// 一覧がスクロールしない大きさにする。
func shoot(t *testing.T, w fyne.Window, width, height float32, name string) {
	t.Helper()
	w.Canvas().(interface{ SetScale(float32) }).SetScale(2)
	w.Resize(fyne.NewSize(width, height))
	time.Sleep(300 * time.Millisecond)
	f, err := os.Create(filepath.Join(os.Getenv("SITE_IMAGES"), name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, w.Canvas().Capture()); err != nil {
		t.Fatal(err)
	}
}

// openSite は、見出しに作業用の長いパスが写らないよう、相対パスでファイルを開く。
func openSite(t *testing.T, left, right string) *fileCompare {
	t.Helper()
	fc := &fileCompare{leftPath: left, rightPath: right, current: -1, selected: -1}
	fc.win = siteApp(t).NewWindow("MacMerge")
	fc.win.SetPadded(true)
	fc.build()
	fc.reload()
	fc.win.Resize(fyne.NewSize(1200, 870))
	fc.win.Canvas().Focus(fc.list)
	return fc
}

func TestSiteImages(t *testing.T) {
	if os.Getenv("SITE_IMAGES") == "" {
		t.Skip("SITE_IMAGES がありません")
	}
	back, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(back)
	before := time.Date(2026, 11, 20, 18, 4, 0, 0, time.Local)
	after := time.Date(2026, 12, 18, 10, 32, 0, 0, time.Local)
	const file = "app/Services/CartTotal.php"
	putDated(t, "shop-old/"+file, shopOld, before)
	putDated(t, "shop-new/"+file, shopNew, after)
	for _, f := range []struct{ path, left, right string }{
		{"README.md", "# ショップ\n", "# ショップ\n\n送料の説明を追加\n"},
		{"app/Models/Cart.php", "<?php\n", "<?php\n"},
		{"app/Models/Coupon.php", "", "<?php // クーポン\n"},
		{"app/Models/Order.php", "<?php\n", "<?php\n"},
		{"app/Services/OldMailer.php", "<?php // 使っていない\n", ""},
		{"config/mail.php", "<?php return ['from' => 'a'];\n", "<?php return ['from' => 'b'];\n"},
		{"config/shop.php", "<?php\n", "<?php\n"},
		{"resources/お知らせ.txt", "年末の営業について\n", "年末年始の営業について\n"},
		{"resources/利用規約.txt", "第1条\n", "第1条\n"},
		{"tests/CartTotalTest.php", "", "<?php // 送料のテスト\n"},
	} {
		if f.left != "" {
			putDated(t, "shop-old/"+f.path, f.left, before)
		}
		if f.right != "" {
			at := after
			if f.left == f.right {
				at = before
			}
			putDated(t, "shop-new/"+f.path, f.right, at)
		}
	}

	t.Run("ファイル比較", func(t *testing.T) {
		fc := openSite(t, "shop-old/"+file, "shop-new/"+file)
		fc.goTo(1)
		shoot(t, fc.win, 1200, 790, "main")
	})
	t.Run("検索と置換", func(t *testing.T) {
		fc := openSite(t, "shop-old/"+file, "shop-new/"+file)
		fc.setCaret(caret{left: false, pos: edit.Pos{}})
		fc.find.open(true)
		fc.find.query.SetText("$total")
		fc.find.with.SetText("$subtotal")
		shoot(t, fc.win, 1200, 870, "find")
	})
	t.Run("フォルダ比較", func(t *testing.T) {
		fv := &folderCompare{left: "shop-old", right: "shop-new", selected: -1, background: func(f func()) { f() }}
		fv.app = siteApp(t)
		fv.win = fv.app.NewWindow("MacMerge")
		fv.build()
		fv.items, fv.err = folder.Compare(fv.left, fv.right)
		fv.applyFilter()
		shoot(t, fv.win, 1100, 640, "folder")
	})
}

package textfile

// guessJapanese は、Shift_JIS としても EUC-JP としても読めるデータの文字コードを決める。
// もう一方の可能性も残るとき、sure は false。
//
// どちらでも読めるのは、Shift_JIS なら半角カナ、EUC-JP なら普通の日本語（特に仮名）のことが多い。
// それぞれの読み方で、よく使う文字は軽く、めったに使わない文字や並びは重く数え、軽いほうを選ぶ。
func guessJapanese(data []byte) (enc Encoding, sure bool) {
	const margin = 12
	d := costSJIS(data) - costEUC(data)
	if d > 0 {
		return EUCJP, d > margin
	}
	return ShiftJIS, d < -margin
}

// costEUC は、EUC-JP として読んだときの不自然さ。data は EUC-JP として正しいこと。
func costEUC(data []byte) int {
	cost := 0
	for i := 0; i < len(data); i++ {
		b := data[i]
		if b < 0x80 {
			continue
		}
		i++ // 2 バイト目
		switch {
		case b == 0x8F: // 補助漢字
			i++
			cost += 20
		case b == 0x8E: // 半角カナ。使うファイルは珍しいが、使うなら続けて出る
			cost += 14
			if i >= 3 && data[i-3] == 0x8E {
				cost -= 6
			}
		case b == 0xA4: // ひらがな
			cost += 5
		case b == 0xA5: // カタカナ
			cost += 6
		case b == 0xA1: // 記号。よく使うのは 、。・ー「」 など
			cost += 7
		case b == 0xA3: // 全角の英数字
			cost += 8
		case b >= 0xB0 && b <= 0xCF: // 第一水準の漢字
			cost += 10
		case b >= 0xD0 && b <= 0xF4: // 第二水準の漢字
			cost += 16
		default:
			cost += 14
		}
	}
	return cost
}

// costSJIS は、Shift_JIS として読んだときの不自然さ。data は Shift_JIS として正しいこと。
func costSJIS(data []byte) int {
	cost := 0
	prev := byte(0) // 直前の半角カナ（無ければ 0）
	for i := 0; i < len(data); i++ {
		b := data[i]
		switch {
		case b < 0x80:
			prev = 0
			continue
		case b < 0xA1 || b >= 0xE0: // 2 バイト文字
			i++
			prev = 0
			switch {
			case b < 0xA1: // 第一水準の漢字など
				cost += 10
			case b < 0xF0: // 第二水準の漢字など
				cost += 16
			default: // 外字など
				cost += 20
			}
			continue
		}
		cost += costHalfKana(prev, b)
		prev = b
	}
	return cost
}

// costHalfKana は、半角カナ prev の次に b が来ることの不自然さ。
func costHalfKana(prev, b byte) int {
	const odd = 8 // 日本語の言葉では、まず出てこない並び
	in := func(from, to byte) bool { return prev >= from && prev <= to }
	voiced := prev == 0xDE || prev == 0xDF
	ok := true
	switch {
	case b <= 0xA5: // ｡｢｣､･
		return 7
	case b >= 0xA7 && b <= 0xAB: // ｧｨｩｪｫ は、ﾌｧ ﾃｨ ｳｪ ｼﾞｪ など
		ok = voiced || prev == 0xCC || prev == 0xC3 || prev == 0xC4 || prev == 0xB3 || prev == 0xBC || prev == 0xC1 || prev == 0xB2 || prev == 0xB8
	case b >= 0xAC && b <= 0xAE: // ｬｭｮ は、イ段のあと
		ok = voiced || prev == 0xB7 || prev == 0xBC || prev == 0xC1 || prev == 0xC6 || prev == 0xCB || prev == 0xD0 || prev == 0xD8 || prev == 0xCC || prev == 0xC3
	case b == 0xAF, b == 0xB0, b == 0xDD: // ｯ ｰ ﾝ は、言葉の途中
		ok = prev > 0xA5
	case b == 0xDE: // 濁点
		ok = prev == 0xB3 || in(0xB6, 0xC4) || in(0xCA, 0xCE)
	case b == 0xDF: // 半濁点
		ok = in(0xCA, 0xCE)
	}
	if !ok {
		return 5 + odd
	}
	if b >= 0xDE {
		return 3
	}
	return 5
}

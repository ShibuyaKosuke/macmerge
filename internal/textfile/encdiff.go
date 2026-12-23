package textfile

// HasBOM は、ファイルの先頭に BOM があるかを返す。UTF-16 は BOM のあるものだけを扱う。
func (f *File) HasBOM() bool { return f.BOM || f.Enc == UTF16LE || f.Enc == UTF16BE }

// Format は文字コードの表示名。UTF-8 は、BOM の有無も分かるようにする。
func (f *File) Format() string {
	if f.BOM {
		return f.Enc.String() + " BOM 付き"
	}
	return f.Enc.String()
}

// EncodingDiff は、左右の文字コードの違い。文字の差異とは別に数える。
type EncodingDiff struct {
	Encoding bool // 文字コードが違う
	BOM      bool // 文字コードは同じ UTF-8 で、BOM が片側にだけある
}

// Any は違いがあるかを返す。
func (d EncodingDiff) Any() bool { return d.Encoding || d.BOM }

// CompareEncoding は、左右の文字コードと BOM を比べる。
func CompareEncoding(l, r *File) EncodingDiff {
	// 中身が無い側は文字コードが決まらない。反対側に行があれば、違いは行の差異で分かる
	if l.blank() && len(r.Lines) > 0 || r.blank() && len(l.Lines) > 0 {
		return EncodingDiff{}
	}
	return EncodingDiff{Encoding: l.Enc != r.Enc, BOM: l.Enc == r.Enc && l.BOM != r.BOM}
}

// blank は、行も BOM も無いかを返す。
func (f *File) blank() bool { return len(f.Lines) == 0 && !f.HasBOM() }

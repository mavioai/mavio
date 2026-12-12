package zhconv

import "testing"

func TestConvert(t *testing.T) {
	for _, c := range []struct {
		d        Direction
		in, want string
	}{
		{ToSimplified, "這裡的頭髮", "这里的头发"},
		{ToSimplified, "沒關係哦，OK", "没关系哦，OK"},
		{ToTraditional, "这里的头发", "這裏的頭髮"},
		{ToTraditional, "我们去了图书馆", "我們去了圖書館"},
		{ToTraditional, "", ""},
	} {
		conv, err := New(c.d)
		if err != nil {
			t.Fatal(err)
		}
		if got := conv.Convert(c.in); got != c.want {
			t.Errorf("Convert(%q) = %q, want = %q", c.in, got, c.want)
		}
	}
}

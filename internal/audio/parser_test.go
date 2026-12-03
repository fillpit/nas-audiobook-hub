package audio

import (
	"reflect"
	"testing"
)

func TestParseBookDirName(t *testing.T) {
	cases := []struct {
		raw      string
		title    string
		author   string
		narrator string
	}{
		{
			raw:      "【喜马拉雅】三体（王明军演播）(全集)",
			title:    "三体",
			narrator: "王明军",
		},
		{
			raw:      "[懒人听书] 凡人修仙传_大斌播讲 [MP3]",
			title:    "凡人修仙传",
			narrator: "大斌",
		},
		{
			raw:      "鬼吹灯（天下霸唱著） - 周建龙",
			title:    "鬼吹灯",
			author:   "天下霸唱",
			narrator: "周建龙",
		},
		{
			raw:      "雪中悍刀行 作者：烽火戏诸侯 主播：大斌",
			title:    "雪中悍刀行",
			author:   "烽火戏诸侯",
			narrator: "大斌",
		},
		{
			raw:      "明朝那些事儿.当年明月.演播王更新.2018.AAC.128kbps",
			title:    "明朝那些事儿",
			author:   "当年明月",
			narrator: "王更新",
		},
		{
			raw:      "侯卫东官场笔记.一路听天下.演播小桥老树.2021.AAC.96kbps",
			title:    "侯卫东官场笔记",
			author:   "一路听天下",
			narrator: "小桥老树",
		},
		{
			raw:      "道门阴阳人.壹声云响.演播壹声云响.2020.AAC.96~128kbps",
			title:    "道门阴阳人",
			author:   "壹声云响",
			narrator: "壹声云响",
		},
		{
			raw:      "静静的顿河(李野墨)[120回]",
			title:    "静静的顿河",
			narrator: "李野墨",
		},
		{
			raw:      "白鹿原-演播李野默-共42回",
			title:    "白鹿原",
			narrator: "李野默",
		},
		{
			raw:      "平凡的世界第3部(李野默)[53回]",
			title:    "平凡的世界第3部",
			narrator: "李野默",
		},
	}

	for _, tc := range cases {
		got := ParseBookDirName(tc.raw)
		if got.Title != tc.title || got.Author != tc.author || got.Narrator != tc.narrator {
			t.Fatalf("ParseBookDirName(%q) = %+v, want title=%q author=%q narrator=%q",
				tc.raw, got, tc.title, tc.author, tc.narrator)
		}
	}
}

func TestIsGenericSeasonDirNameAndParentInference(t *testing.T) {
	for _, s := range []string{"第三季", "第七季｜终局之战", "第2部", "CD1", "Season 2", "上部"} {
		if !IsGenericSeasonDirName(s) {
			t.Fatalf("expected IsGenericSeasonDirName(%q) = true", s)
		}
	}
	for _, s := range []string{"三体", "平凡的世界第3部(李野默)[53回]", "第三季的秘密"} {
		if IsGenericSeasonDirName(s) {
			t.Fatalf("expected IsGenericSeasonDirName(%q) = false", s)
		}
	}

	parsed, genericOnly := ParseBookDirWithParent("第三季", "斗破苍穹（大斌演播）")
	if genericOnly || parsed.Title != "斗破苍穹 第三季" || parsed.Narrator != "大斌" {
		t.Fatalf("unexpected parent inference: parsed=%+v genericOnly=%v", parsed, genericOnly)
	}

	_, genericOnly2 := ParseBookDirWithParent("第三季", "")
	if !genericOnly2 {
		t.Fatalf("expected isolated season folder to set genericOnly=true")
	}
}

func TestParseChineseNumber(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"一", 1},
		{"十", 10},
		{"十二", 12},
		{"二十三", 23},
		{"一百零五", 105},
		{"一百一十", 110},
		{"一千二百三十四", 1234},
		{"两百", 200},
		{"007", 7},
	}

	for _, tc := range cases {
		got, ok := ParseChineseNumber(tc.in)
		if !ok || got != tc.want {
			t.Fatalf("ParseChineseNumber(%q) = (%d, %v), want (%d, true)", tc.in, got, ok, tc.want)
		}
	}
}

func TestSortEpisodesChineseAudiobook(t *testing.T) {
	files := []string{
		"番外篇 大结局彩蛋.mp3",
		"第10集 幽灵倒计时.mp3",
		"三体 第2集 农场主假说【喜马拉雅】.mp3",
		"第十二章 黑暗森林.mp3",
		"序章 疯狂年代.mp3",
		"第3集(下) 射手与农场主.mp3",
		"第3集(上) 射手与农场主.mp3",
		"001_第1集 科学边界.mp3",
		"第100集 智子.mp3",
	}

	parsed := make([]ParsedEpisode, 0, len(files))
	for _, f := range files {
		parsed = append(parsed, ParseEpisodeFileName(f, "三体"))
	}
	SortEpisodes(parsed)

	var got []string
	for _, p := range parsed {
		got = append(got, p.RawFileName)
	}

	want := []string{
		"序章 疯狂年代.mp3",
		"001_第1集 科学边界.mp3",
		"三体 第2集 农场主假说【喜马拉雅】.mp3",
		"第3集(上) 射手与农场主.mp3",
		"第3集(下) 射手与农场主.mp3",
		"第10集 幽灵倒计时.mp3",
		"第十二章 黑暗森林.mp3",
		"第100集 智子.mp3",
		"番外篇 大结局彩蛋.mp3",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SortEpisodes mismatch:\ngot:  %v\nwant: %v", got, want)
	}
}

func TestFormatEpisodeFileName(t *testing.T) {
	if got := FormatEpisodeFileName(2, 50, "第2集: 农场主/假说", ".M4A"); got != "02 - 第2集_ 农场主_假说.m4a" {
		t.Fatalf("unexpected formatted name (<100): %q", got)
	}
	if got := FormatEpisodeFileName(2, 320, "第2集 农场主", "mp3"); got != "002 - 第2集 农场主.mp3" {
		t.Fatalf("unexpected formatted name (<1000): %q", got)
	}
	if got := FormatEpisodeFileName(2, 1200, "第2集 农场主", ".mp3"); got != "0002 - 第2集 农场主.mp3" {
		t.Fatalf("unexpected formatted name (>=1000): %q", got)
	}
}

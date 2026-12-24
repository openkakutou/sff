package sff

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestCorpus_ReadersAgreeWithIkemenGO is the equality of the readers with the
// oracle (ikemen_oracle_test.go) on every .sff of a collection, sheet by
// sheet, sprite by sprite: size, palette indices and palette colours of a v1
// sprite, final colours of a v2 sprite, and the palette number Load gives.
// It is opt-in: set SFF_CORPUS_DIR; SFF_CORPUS_SAMPLE=n takes every nth file and
// SFF_CORPUS_ONLY=text the files whose path holds text.
func TestCorpus_ReadersAgreeWithIkemenGO(t *testing.T) {
	dir := os.Getenv(sffCorpusDirEnv)
	if dir == "" {
		t.Skipf("%s not set", sffCorpusDirEnv)
	}
	sample := 1
	if s := os.Getenv("SFF_CORPUS_SAMPLE"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			t.Fatalf("SFF_CORPUS_SAMPLE %q is not a positive integer", s)
		}
		sample = n
	}
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".sff") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	if only := os.Getenv("SFF_CORPUS_ONLY"); only != "" {
		var kept []string
		for _, path := range paths {
			if strings.Contains(path, only) {
				kept = append(kept, path)
			}
		}
		paths = kept
	}

	defer func() { oracleSheetIsCharacter = true }()
	var sheets, v1Sheets, v2Sheets, sprites, threePlane, notLoaded int
	var differing, notLoadedNames []string
	for p := 0; p < len(paths); p += sample {
		data, err := os.ReadFile(paths[p])
		if err != nil || len(data) < 16 || string(data[:11]) != "ElecbyteSpr" {
			continue
		}
		name := strings.TrimPrefix(paths[p], dir+"/")
		sheets++
		// a stage, a lifebar, a motif or a font is not a character: its first sprite is read like any other
		// (the directory given may be the "chars" folder itself, as for the character measures)
		oracleSheetIsCharacter = strings.HasPrefix(name, "chars/") || filepath.Base(dir) == "chars"
		oracle := readIkemenSheet(data)
		if oracle.err != nil {
			notLoaded++
			notLoadedNames = append(notLoadedNames, name+": "+oracle.err.Error())
			continue
		}
		var n, flat int
		var problems []string
		if data[15] == 2 {
			v2Sheets++
			n, problems = compareV2Sheet(data, oracle)
		} else {
			v1Sheets++
			n, flat, problems = compareV1Sheet(data, oracle)
		}
		sprites += n
		threePlane += flat
		if len(problems) > 0 {
			differing = append(differing, name+": "+strings.Join(problems[:min(3, len(problems))], " | ")+" ("+strconv.Itoa(len(problems))+" sprites)")
		}
	}
	t.Logf("%d sheets (%d v1, %d v2), %d sprites compared, %d 3-plane sprites left out (decision 022 draws them in colour, Ikemen GO garbled)", sheets, v1Sheets, v2Sheets, sprites, threePlane)
	t.Logf("%d sheets the oracle cannot load: %s", notLoaded, strings.Join(notLoadedNames, "; "))
	// Ikemen GO cannot load this sheet either (sprite 0 of group 9000 reads a palette past the end of the
	// file, loadSff fails), so it is named here and nothing else may be unreadable.
	for _, name := range notLoadedNames {
		if !strings.HasSuffix(strings.SplitN(name, ": ", 2)[0], "Scarlet Witch/Template.sff") {
			t.Errorf("the oracle cannot load %s", name)
		}
	}
	t.Logf("%d sheets with a sprite that differs from the oracle", len(differing))
	for _, d := range differing {
		t.Errorf("differs: %s", d)
	}
}

// compareV1Sheet returns how many sprites were compared, how many were left out because
// they are 3-plane, and the sprites that differ.
func compareV1Sheet(data []byte, oracle ikemenSheet) (compared, threePlane int, problems []string) {
	r := bytes.NewReader(data)
	table, err := ParseV1(r)
	if err != nil {
		return 0, 0, []string{"ParseV1: " + err.Error()}
	}
	groups, err := Load(r)
	loaded := map[oracleKey]Sprite{}
	if err != nil {
		problems = append(problems, "Load: "+err.Error())
	}
	for _, g := range groups {
		for _, s := range g.Sprites {
			// Load lists a key held twice once per sprite: the first is the one Ikemen GO keeps
			if _, ok := loaded[oracleKey{s.Group, s.Image}]; !ok {
				loaded[oracleKey{s.Group, s.Image}] = s
			}
		}
	}
	firstSeen := map[oracleKey]bool{}
	for i, want := range oracle.sprites {
		key := oracleKey{want.group, want.image}
		first := !firstSeen[key]
		firstSeen[key] = true
		header := make([]byte, pcxHeaderSize)
		_, _ = r.ReadAt(header, table.Sprites[i].Offset)
		if table.Sprites[i].Length > 0 && isPCX3Plane(header) {
			threePlane++
			continue
		}
		compared++
		pic := want.picture
		img, perr := ResolveV1Pixels(table, r, i)
		if pic.indices == nil || pic.w*pic.h == 0 {
			// Ikemen GO draws nothing for an image of size 0; sff shows one transparent pixel (decision 027)
			continue
		}
		if perr != nil {
			problems = append(problems, "sprite "+strconv.Itoa(i)+" "+perr.Error())
			continue
		}
		if img.Width != pic.w || img.Height != pic.h || !bytes.Equal(img.Pixels, pic.indices) {
			problems = append(problems, "sprite "+strconv.Itoa(i)+": pixels")
			continue
		}
		pal, err := ResolveV1Palette(table, r, i, nil)
		if err != nil {
			if !pic.paletteOutside {
				problems = append(problems, "sprite "+strconv.Itoa(i)+" palette: "+err.Error())
			}
			continue
		}
		if !pic.paletteOutside {
			for k := 0; k < 256; k++ {
				o := pic.palette[k]
				if pal[k].R != o.R || pal[k].G != o.G || pal[k].B != o.B {
					problems = append(problems, "sprite "+strconv.Itoa(i)+": palette")
					break
				}
			}
		}
		if first {
			if s, ok := loaded[key]; ok && s.Palette != pic.paletteID {
				problems = append(problems, "sprite "+strconv.Itoa(i)+": palette number")
			}
		}
	}
	return compared, threePlane, problems
}

func compareV2Sheet(data []byte, oracle ikemenSheet) (compared int, problems []string) {
	r := bytes.NewReader(data)
	for key, want := range oracle.byKey() {
		compared++
		pixels, w, h, err := ResolveSpritePixels(r, key[0], key[1], nil)
		if want.indices == nil && want.pixels == nil {
			if err == nil {
				problems = append(problems, "sprite "+strconv.Itoa(key[0])+","+strconv.Itoa(key[1])+": drawn, the oracle shows nothing")
			}
			continue
		}
		if err != nil {
			problems = append(problems, "sprite "+strconv.Itoa(key[0])+","+strconv.Itoa(key[1])+": "+err.Error())
			continue
		}
		rgba := want.rgba()
		same := w == want.w && h == want.h && len(pixels) == len(rgba)
		for k := 0; same && k < len(pixels); k++ {
			if pixels[k].A == 0 && rgba[k].A == 0 {
				continue
			}
			same = pixels[k] == rgba[k]
		}
		if !same {
			problems = append(problems, "sprite "+strconv.Itoa(key[0])+","+strconv.Itoa(key[1])+": pixels")
		}
	}
	return compared, problems
}

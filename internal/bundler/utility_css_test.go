package bundler

import (
	"io"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

func raceEnabled() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, setting := range info.Settings {
		if setting.Key == "-race" && setting.Value == "true" {
			return true
		}
	}
	return false
}

func validateCSS(t *testing.T, source string) error {
	t.Helper()
	parser := css.NewParser(parse.NewInputString(source), false)
	for {
		kind, _, _ := parser.Next()
		if kind == css.ErrorGrammar {
			if parser.Err() == io.EOF {
				return nil
			}
			return parser.Err()
		}
	}
}

func TestUtilityCSS(t *testing.T) {
	source := []byte("<main className=\"bg-bp-bg text-bp-fg border-bp-border font-sans p-4 mx-auto w-1/2 min-h-screen max-w-4xl size-8 w-[320px] grid-cols-[240px_1fr] bg-[#0f172a] text-[13px] bg-slate-900/50 hover:bg-blue-700 focus:ring-2 dark:text-white md:hover:bg-blue-500 lg:grid-cols-3 rounded-2xl space-y-2\"/><div class='flex p-4'/> const classes=clsx('items-center', ['gap-2', 'text-sm']); const value=`sm:block ${ok ? 'font-bold' : 'font-normal'}`;")
	got := EmitUtilityCSS(source)
	for _, want := range []string{`.gap-2{gap:0.5rem}`, `.font-bold{font-weight:700}`, `.font-normal{font-weight:400}`, `.w-1\/2{width:50%}`, `.w-\[320px\]{width:320px}`, `.bg-\[\#0f172a\]{background-color:#0f172a}`, `.grid-cols-\[240px_1fr\]{grid-template-columns:240px 1fr}`, `.text-\[13px\]{font-size:13px}`, `.bg-slate-900\/50{background-color:color-mix(in srgb,#0f172a 50%,transparent)}`, `@media (min-width:768px){.md\:hover\:bg-blue-500:hover`, `@media (prefers-color-scheme:dark)`, `.min-h-screen{min-height:100vh}`, `.max-w-4xl{max-width:56rem}`, `.space-y-2>:not([hidden])~:not([hidden]){margin-top:0.5rem}`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s\nin %s", want, got)
		}
	}
	if strings.Count(got, ".p-4{") != 1 {
		t.Fatal("duplicate utility")
	}
	if strings.Index(got, ".hover") > strings.Index(got, "@media (min-width:768px)") {
		t.Fatal("variant ordering")
	}
	if again := EmitUtilityCSS(source, source); again != got {
		t.Fatal("non-deterministic CSS")
	}
	if err := validateCSS(t, BaseTokensCSS()+got); err != nil {
		t.Fatal(err)
	}
}

func TestUtilityFamilies(t *testing.T) {
	source := `flex inline-flex grid block inline-block hidden items-start items-end items-center items-baseline items-stretch justify-start justify-end justify-center justify-between justify-around justify-evenly flex-col flex-row flex-wrap flex-1 grow shrink-0 grid-cols-1 grid-cols-12 col-span-2 col-span-full gap-4 px-4 py-2 pt-1 pr-2 pb-3 pl-4 m-2 mx-auto my-4 mt-2 mr-1 mb-3 ml-5 space-x-2 space-y-4 w-full h-screen min-w-0 min-h-screen max-w-xl size-10 relative absolute fixed sticky inset-0 top-2 right-4 bottom-0 left-1/2 z-50 text-xs text-sm text-base text-lg text-xl text-2xl text-3xl text-4xl text-5xl text-6xl font-normal font-medium font-semibold font-bold tracking-tight leading-relaxed text-left text-center text-right uppercase capitalize tabular-nums truncate whitespace-nowrap bg-white text-black border-transparent ring-red-500 border border-t border-b border-l border-r border-0 border-2 border-4 rounded rounded-sm rounded-md rounded-lg rounded-xl rounded-2xl rounded-3xl rounded-full shadow-sm shadow-md shadow-lg shadow-xl shadow-2xl opacity-50 backdrop-blur backdrop-blur-sm overflow-hidden overflow-x-auto transition transition-all transition-colors duration-200 cursor-pointer sm:block md:flex lg:grid xl:hidden hover:bg-blue-500 focus:text-red-700 active:opacity-50 disabled:cursor-not-allowed dark:bg-zinc-950 -mt-2 -z-10`
	for _, class := range strings.Fields(source) {
		if result, _ := renderUtility(class); result == "" {
			t.Errorf("missing utility: %s", class)
		}
	}
	for name := range paletteRows {
		for _, shade := range []string{"50", "100", "200", "300", "400", "500", "600", "700", "800", "900", "950"} {
			source += " bg-" + name + "-" + shade
		}
	}
	if err := validateCSS(t, EmitUtilityCSS([]byte(source))); err != nil {
		t.Fatal(err)
	}
}

func TestCSSVerifierRejectsFault(t *testing.T) {
	if err := validateCSS(t, `.broken{color:red;:}`); err == nil {
		t.Fatal("CSS validator accepted injected syntax fault")
	}
	for _, class := range []string{`bg-[red;display:none]`, `w-[calc(1px]`, `fake:p-4`, `opacity-200`} {
		if result, _ := renderUtility(class); result != "" {
			t.Errorf("invalid class emitted: %s", class)
		}
	}
}

func BenchmarkUtilityCSS(b *testing.B) {
	source := []byte(strings.Repeat(`<div className="flex items-center px-4 py-2 bg-slate-900/50 hover:bg-blue-700 md:grid-cols-2 w-[320px]">Label</div>`, 100))
	for b.Loop() {
		EmitUtilityCSS(source)
	}
}

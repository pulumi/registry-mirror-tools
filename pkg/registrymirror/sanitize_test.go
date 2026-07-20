package registrymirror

import "testing"

func TestSanitizeShortcodeDelimiters(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		wantN int
	}{
		{
			name:  "well-formed is unchanged",
			input: `{{< chooser language "typescript" >}}` + "\n" + `{{% choosable language typescript %}}`,
			want:  `{{< chooser language "typescript" >}}` + "\n" + `{{% choosable language typescript %}}`,
			wantN: 0,
		},
		{
			name:  "single space before angle marker",
			input: `{{ < chooser language "typescript" >}}`,
			want:  `{{< chooser language "typescript" >}}`,
			wantN: 1,
		},
		{
			name:  "single space before percent marker",
			input: `{{ % choosable language typescript %}}`,
			want:  `{{% choosable language typescript %}}`,
			wantN: 1,
		},
		{
			name:  "both malformed markers on adjacent lines (the megaport case)",
			input: `{{ < chooser language "typescript,python,go,csharp,java,yaml" >}}` + "\n" + `{{ % choosable language typescript %}}`,
			want:  `{{< chooser language "typescript,python,go,csharp,java,yaml" >}}` + "\n" + `{{% choosable language typescript %}}`,
			wantN: 2,
		},
		{
			name:  "multiple spaces and a tab",
			input: "{{   <a >}}\n{{\t% b %}}",
			want:  "{{<a >}}\n{{% b %}}",
			wantN: 2,
		},
		{
			name:  "non-breaking space (U+00A0) is repaired",
			input: "{{ < chooser language \"go\" >}}",
			want:  `{{< chooser language "go" >}}`,
			wantN: 1,
		},
		{
			name:  "go template expression is left untouched",
			input: `{{ .Value }} and {{ if .Cond }}x{{ end }}`,
			want:  `{{ .Value }} and {{ if .Cond }}x{{ end }}`,
			wantN: 0,
		},
		{
			name:  "closing delimiter space is preserved",
			input: `{{< chooser language "typescript,python,go,csharp,java,yaml" >}}`,
			want:  `{{< chooser language "typescript,python,go,csharp,java,yaml" >}}`,
			wantN: 0,
		},
		{
			name:  "empty content",
			input: "",
			want:  "",
			wantN: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, n := sanitizeShortcodeDelimiters(tt.input)
			if got != tt.want {
				t.Errorf("content =\n%q\nwant\n%q", got, tt.want)
			}
			if n != tt.wantN {
				t.Errorf("repair count = %d, want %d", n, tt.wantN)
			}
		})
	}
}

package main

import (
	"strings"
	"testing"
)

func TestProcessKeepsCommentsAndRenamesReferencesAndCollisions(t *testing.T) {
	input := "export interface RepoFoo { value: string; }\n" +
		"export interface RepoGroupInvitation { group: RepoFoo; }\n" +
		"export interface V1GroupInvitation { token: string; }\n" +
		"export interface Example {\n" +
		"  /** Note:\n   * null and RepoFoo are just documentation. */\n" +
		"  update: string; // null\n" +
		"  candidate: string; expiresAt: string | null;\n" +
		"  refs: Record<string,RepoFoo>;\n" +
		"  both: RepoGroupInvitation | V1GroupInvitation;\n" +
		"  literal: \"null\";\n" +
		"}\n"
	got := process(input)
	for _, expected := range []string{
		"export interface Foo", "export interface RepoGroupInvitation { group: Foo; }",
		"export interface GroupInvitation { token: string; }", "refs: Record<string,Foo>;",
		"candidate: string; expiresAt?: Date | string | null;", "update: string; // null",
		"both: RepoGroupInvitation | GroupInvitation;", "literal: \"null\";",
		"  /** Note:\n   * null and RepoFoo are just documentation. */",
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("missing %q in:\n%s", expected, got)
		}
	}
	if second := process(got); second != got {
		t.Fatalf("second pass changed the output:\n%s", second)
	}
}

func TestAttachmentCalendarDateStaysString(t *testing.T) {
	got := process("export interface RepoAttachmentDetails { date: string; createdAt: string; }\n" +
		"export interface RepoOther { date: string; }\n")
	for _, want := range []string{
		"export interface AttachmentDetails { date: string; createdAt: Date | string; }",
		"export interface Other { date: Date | string; }",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func TestAttachmentCategoryVariantFieldsAreOptionalButNotNullable(t *testing.T) {
	got := process("export interface V1AttachmentCategoryResponse { id: string; group: string; label: string; archived: boolean; }")
	want := "export interface AttachmentCategoryResponse { id: string; group: string; label?: string; archived?: boolean; }"
	if !strings.Contains(got, want) {
		t.Fatalf("missing %q in %s", want, got)
	}
}

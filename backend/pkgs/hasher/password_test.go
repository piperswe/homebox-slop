package hasher

import (
	"strings"
	"testing"
)

func TestHashPassword(t *testing.T) {
	t.Parallel()
	type args struct {
		password      string
		invalidInputs []string
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "letters_and_numbers",
			args: args{
				password:      "password123456788",
				invalidInputs: []string{"testPassword", "AnotherBadPassword", "ThisShouldNeverWork", "1234567890"},
			},
		},
		{
			name: "letters_number_and_special",
			args: args{
				password:      "!2afj3214pofajip3142j;fa",
				invalidInputs: []string{"testPassword", "AnotherBadPassword", "ThisShouldNeverWork", "1234567890"},
			},
		},
		{
			name: "extra_long_password",
			args: args{
				password:      "this_is_a_very_long_password_that_should_be_hashed_properly_and_still_work_with_the_check_function",
				invalidInputs: []string{"testPassword", "AnotherBadPassword", "ThisShouldNeverWork", "1234567890"},
			},
		},
		{
			name: "empty_password",
			args: args{
				password:      "",
				invalidInputs: []string{"testPassword", "AnotherBadPassword", "ThisShouldNeverWork", "1234567890"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := HashPassword(tt.args.password)
			if (err != nil) != tt.wantErr {
				t.Errorf("HashPassword() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			check, _ := CheckPasswordHash(tt.args.password, got)
			if !check {
				t.Errorf("CheckPasswordHash() failed to validate password=%v against hash=%v", tt.args.password, got)
			}

			for _, invalid := range tt.args.invalidInputs {
				check, _ := CheckPasswordHash(invalid, got)
				if check {
					t.Errorf("CheckPasswordHash() improperly validated password=%v against hash=%v", invalid, got)
				}
			}
		})
	}
}

func TestHashPasswordEncodesActiveParameters(t *testing.T) {
	if !enabled {
		t.Skip("password protection disabled")
	}
	previous := p
	changed := *p
	changed.iterations++
	p = &changed
	t.Cleanup(func() { p = previous })

	const password = "password format fixture"
	encoded, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	stored, _, _, err := decodeHash(encoded)
	if err != nil || stored.iterations != changed.iterations {
		t.Fatal("encoded parameters differ from the parameters used to hash")
	}
	if match, _ := CheckPasswordHash(password, encoded); !match {
		t.Fatal("new credential failed to verify")
	}
}

func TestHashPasswordRejectsCorruptStoredCredentials(t *testing.T) {
	if !enabled {
		t.Skip("password protection disabled")
	}
	const password = "password format fixture"
	encoded, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []func([]string){
		func(fields []string) { fields[1] = "unknown" },
		func(fields []string) { fields[3] = "m=65536,t=0,p=2" },
		func(fields []string) { fields[3] = "m=65536,t=3,p=0" },
		func(fields []string) { fields[4] = "" },
		func(fields []string) { fields[5] = "" },
	} {
		fields := strings.Split(encoded, "$")
		corrupt(fields)
		if match, _ := CheckPasswordHash(password, strings.Join(fields, "$")); match {
			t.Fatal("corrupt stored credential was accepted")
		}
	}
}

func TestDecodeHashRejectsTrailingHeaderData(t *testing.T) {
	for _, header := range []string{
		"v=19extra$m=8,t=1,p=1",
		"v=19$m=8,t=1,p=1extra",
	} {
		t.Run(header, func(t *testing.T) {
			if _, _, _, err := decodeHash("$argon2id$" + header + "$YQ$Yg"); err == nil {
				t.Fatal("accepted trailing header data")
			}
		})
	}
}

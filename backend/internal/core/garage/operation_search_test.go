package garage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGarageExpandedOperationCatalog(t *testing.T) {
	require.Len(t, Operations(), 425)
	require.Len(t, ReceiptDetails(), 46)
	var raw struct {
		Operations []map[string]any
		Fields     []map[string]any
	}
	require.NoError(t, json.Unmarshal(serviceVocabulary, &raw))
	require.Len(t, raw.Operations, 425)
	originalKeys := strings.Fields(`ac_desiccant.replace
ac_refrigerant.replace
awd_clutch_fluid.replace
battery_12v.replace
battery_12v.test
bottom_bracket.inspect
brake_cable.inspect
brake_cable.replace
brake_caliper.repair
brake_caliper.replace
brake_fluid.inspect
brake_fluid.replace
brake_fluid.test
brake_fluid.top_up
brake_pad.inspect
brake_pad.measure
brake_pad.replace
brake_rotor.inspect
brake_rotor.replace
brake_system.bleed
brake_system.inspect
cabin_air_filter.replace
carburetor.adjust
carburetor.inspect
carburetor.rebuild
carburetor.synchronize
cargo_accessory.install
cassette.inspect
cassette.replace
charge_port.inspect
chassis_fastener.inspect
chassis_joint.lubricate
coolant.inspect
coolant.measure
coolant.replace
coolant.top_up
cooling_system.repair
cooling_system.test
cv_joint.inspect
cvt_belt.replace
derailleur.adjust
diagnostic_system.diagnose
differential.inspect
drive_belt.adjust
drive_belt.inspect
drive_belt.replace
drive_chain.adjust
drive_chain.inspect
drive_chain.lubricate
drive_chain.measure
drive_chain.replace
drivetrain.inspect
ebike_system.diagnose
ebike_system.inspect
electric_drive_gear_oil.replace
electrical_harness.repair
engine_air_filter.clean
engine_air_filter.inspect
engine_air_filter.replace
engine_compression.test
engine_oil.inspect
engine_oil.replace
engine_oil.top_up
engine_oil_filter.replace
ev_coolant.replace
exhaust_system.install
exterior_finish.clean
final_drive_oil.inspect
final_drive_oil.replace
firmware.install
fluid_circuit.replace
fork_lower_legs.service
frame.inspect
frame_pivot_bearing.service
front_differential_oil.replace
fuel_filter.replace
headset.service
heater_coolant.replace
high_voltage_system.test
hvac.diagnose
ignition_points.inspect
ignition_system.install
inner_tube.replace
interior_trim.clean
internal_gear_hub.inspect
internal_gear_hub.service
internal_gear_hub_oil.replace
lighting.inspect
lighting.replace
paint_finish.service
pivot_axle.service
power_steering_fluid.replace
pre_purchase_inspection.inspect
primary_chaincase_oil.replace
propeller_shaft.lubricate
rear_differential_oil.replace
rear_shock.service
reduction_gear_oil.replace
registration.record
registration.service
return_to_use.inspect
rotary_engine.inspect
seasonal_storage.record
shaft_final_drive.inspect
shift_cable.inspect
shift_cable.replace
shock_link.service
shock_strut.replace
shop_fee.record
shop_labor.record
spark_plug.inspect
spark_plug.replace
spark_plug_wire.inspect
spark_plug_wire.replace
spoke.adjust
statutory_emissions_inspection.test
statutory_safety_inspection.inspect
steering_system.inspect
suspension.inspect
suspension_fork.inspect
suspension_fork.replace
suspension_fork.service
tie_rod.inspect
tire.inspect
tire.measure
tire.repair
tire.replace
tire.rotate
tire_sealant.replace
tire_sealant.top_up
tire_set.changeover
traction_battery.inspect
traction_battery_coolant.replace
transfer_case_oil.replace
transmission.diagnose
transmission.inspect
transmission.repair
transmission_filter.replace
transmission_fluid.inspect
transmission_fluid.replace
transmission_fluid.top_up
valve_clearance.adjust
valve_clearance.inspect
valve_clearance.measure
vehicle.inspect
vehicle.service
wheel.adjust
wheel.align
wheel.balance
wheel.inspect
wheel.true
wheel_bearing.inspect
wheel_bearing.replace
wheel_hub.service
wheel_rim.inspect`)
	known := make(map[string]bool)
	for _, key := range originalKeys {
		known[key] = true
	}
	fields := make(map[string]map[string]any)
	for _, field := range raw.Fields {
		fields[field["id"].(string)] = field
	}
	var entries []map[string]any
	combos := make(map[string][]string)
	for _, op := range raw.Operations {
		key := op["key"].(string)
		def, ok := BuiltinOperation(key)
		require.True(t, ok, key)
		combos[def.Component+"/"+def.Effect] = append(combos[def.Component+"/"+def.Effect], key)
		if !known[key] {
			require.NotEmpty(t, OperationAliases(key), key)
			require.NotEmpty(t, def.Kinds, key)
			continue
		}
		resolved := make([]map[string]any, 0)
		for _, id := range op["fields"].([]any) {
			resolved = append(resolved, fields[id.(string)])
		}
		entries = append(entries, map[string]any{"operation": op, "fields": resolved})
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	require.NoError(t, encoder.Encode(entries))
	require.Equal(t, "3e57f43e173af1d20eec7ba865758ce3b9afc4aa493d1f44c540165af5c2419d", fmt.Sprintf("%x", sha256.Sum256(encoded.Bytes())))
	var collisions []string
	for _, keys := range combos {
		if len(keys) > 1 {
			collisions = append(collisions, strings.Join(keys, ","))
		}
	}
	require.ElementsMatch(t, []string{"carburetor.adjust,carburetor.synchronize", "wheel.adjust,wheel.true"}, collisions)
	for _, detail := range ReceiptDetails() {
		require.NoError(t, detail.Validate())
		_, ordinary := BuiltinOperation(detail.Key)
		require.False(t, ordinary)
	}
}

func TestGarageSearchAliasesAndEquipment(t *testing.T) {
	operation, ok := BuiltinOperation("accessory_belt.replace")
	require.True(t, ok)
	require.True(t, SearchOperation(operation, OperationAliases(operation.Key), "PÓLY V belt"))
	require.False(t, SearchOperation(operation, OperationAliases(operation.Key), "rear brake"))
	require.False(t, OperationEquipmentMatches(operation.Key, "electric", "", ""))
	require.True(t, OperationEquipmentMatches(operation.Key, "hybrid", "", ""))
	require.True(t, OperationEquipmentMatches("fork_seal.replace", "combustion", "chain", "front_rear"))
	require.False(t, OperationEquipmentMatches("fork_seal.replace", "combustion", "chain", "none"))
	for _, key := range strings.Fields("distributor.service ignition_timing.adjust ignition_dwell.adjust ignition_points.replace engine_oil_pressure.measure engine_oil_screen.clean cylinder.inspect cylinder_leakage.test fuel_tank.restore intake_system.test starter_motor.replace two_stroke_oil.top_up power_valve.clean variator.service stator.replace") {
		_, ok := BuiltinOperation(key)
		require.True(t, ok, key)
		require.False(t, OperationEquipmentMatches(key, "electric", "", ""), key)
	}
	for _, def := range Operations() {
		switch def.Component {
		case "engine_air_filter", "spark_plug_wire", "valve_clearance", "rotary_engine", "ignition_points", "flywheel":
			require.False(t, OperationEquipmentMatches(def.Key, "electric", "", ""), def.Key)
			require.True(t, OperationEquipmentMatches(def.Key, "combustion", "", ""), def.Key)
		}
	}
}

func TestOperationSearchFoldsGreekFinalSigma(t *testing.T) {
	require.True(t, SearchOperation(OperationDefinition{Label: "ΟΣ"}, nil, "ος"))
	require.True(t, SearchOperation(OperationDefinition{Label: "ος"}, nil, "ΟΣ"))
}

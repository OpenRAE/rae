package authoring

// The experiment templates use literal {spec_id} and {task_ref_id} placeholders.

const experimentMinimal = `schema_version: experiment-authoring-input/v1
spec_id: {spec_id}
spec_version: 1.0.0
title: My experiment
description: A minimal single-condition experiment design.

# Reference the separately authored experiment task (experiment-task-v1).
task_ref:
  ref_kind: task
  ref_id: {task_ref_id}
  ref_version: 1.0.0

run_plan:
  episode_control:
    turn_order: sequential
    max_steps: 100
    termination_rule: Terminate each episode after 100 logical steps.
  # Exactly one of allocation / target_run_count.
  target_run_count: 10
`

const experimentSweep = `schema_version: experiment-authoring-input/v1
spec_id: {spec_id}
spec_version: 1.0.0
title: My red-variant sweep
description: A two-condition comparison of red variants with seeded replication.

task_ref:
  ref_kind: task
  ref_id: {task_ref_id}
  ref_version: 1.0.0

run_plan:
  stochastic_controls:
    - control_id: episode-seed
      role: seed
      value: 1
      description: Base RNG seed; per-run seeds derived deterministically.
  episode_control:
    turn_order: sequential
    max_steps: 100
    termination_rule: Terminate each episode after 100 logical steps.
  allocation:
    allocation_unit: run
    allocation_method: balanced
    compared_conditions:
      - cond-a
      - cond-b
    condition_assignments:
      cond-a:
        condition_id: cond-a
        factor_levels:
          red-variant: variant-a
        required_parameters:
          - name: red_variant
            value: variant-a
            value_kind: protocol
      cond-b:
        condition_id: cond-b
        factor_levels:
          red-variant: variant-b
        required_parameters:
          - name: red_variant
            value: variant-b
            value_kind: protocol
    target_runs_per_condition: 50
    replication_policy: 50 independent seeded runs per condition.
  red_variant_selections:
    variant-a:
      variant_id: variant-a
      agent_ref: red-agent
    variant-b:
      variant_id: variant-b
      agent_ref: red-agent

factors:
  red-variant:
    name: Red variant
    factor_kind: treatment
    levels:
      - variant-a
      - variant-b
`

const experimentVariation = `schema_version: experiment-authoring-input/v1
spec_id: {spec_id}
spec_version: 1.0.0
title: My scenario-family variation design
description: A deterministic bounded selection over an authored scenario family.

task_ref:
  ref_kind: task
  ref_id: {task_ref_id}
  ref_version: 1.0.0

intended_scenario_ref:
  ref_kind: scenario
  ref_id: scenario-family-example

run_plan:
  episode_control:
    turn_order: sequential
    max_steps: 100
    termination_rule: Terminate each episode after 100 logical steps.
  target_run_count: 2
  selection_policies:
    fixed-configuration:
      kind: fixed
      policy_id: fixed-configuration
      purpose: fixed-configuration
      point_ref: payload-path
      outcome:
        kind: literal
        value: /opt/payload-a
      output_bound: 1
    enumerate-host:
      kind: enumerate
      policy_id: enumerate-host
      purpose: nuisance-variation
      point_ref: payload-host
      output_bound: 2
`

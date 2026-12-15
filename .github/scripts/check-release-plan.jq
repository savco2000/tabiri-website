def without_computed_and_image:
  del(.conditions, .create_time, .creator, .delete_time, .effective_annotations,
      .effective_labels, .etag, .expire_time, .generation, .last_modifier,
      .latest_created_revision, .latest_ready_revision, .observed_generation,
      .reconciling, .terminal_condition, .terraform_labels, .traffic_statuses,
      .uid, .update_time, .uri, .urls, .template[0].containers[0].image);

def has_unknown:
  [paths(scalars) as $path | select(getpath($path) == true)] | length > 0;

[.resource_changes[]? | select(.change.actions != ["no-op"] and .change.actions != ["read"])] as $changes |
([.output_changes[]? | select(.actions != ["no-op"])] | length == 0) and
(($changes | length == 0) or
 (($changes | length == 1) and
  ($changes[0].address == "google_cloud_run_v2_service.web[0]") and
  ($changes[0].change.actions == ["update"]) and
  (($changes[0].change.before | without_computed_and_image) ==
   ($changes[0].change.after | without_computed_and_image)) and
  (($changes[0].change.after_unknown | without_computed_and_image | has_unknown) | not)))
#ifndef OPENSOLID_GEOMETRY_H
#define OPENSOLID_GEOMETRY_H

#include <stddef.h>
#include <stdint.h>

#if defined(__cplusplus)
extern "C" {
#endif

typedef enum OSGeometryPlane {
    OS_GEOMETRY_FRONT = 0,
    OS_GEOMETRY_TOP = 1,
    OS_GEOMETRY_RIGHT = 2
} OSGeometryPlane;

typedef enum OSGeometryProfile {
    OS_GEOMETRY_RECTANGLE = 0,
    OS_GEOMETRY_CIRCLE = 1,
    OS_GEOMETRY_POLYGON = 2,
    OS_GEOMETRY_REGULAR_POLYGON = 3,
    OS_GEOMETRY_INSCRIBED_POLYGON = 4,
    OS_GEOMETRY_SLOT = 5,
    OS_GEOMETRY_ROTATED_RECTANGLE = 6,
    OS_GEOMETRY_ELLIPSE = 7,
    OS_GEOMETRY_COMPOSITE_LOOP = 8
} OSGeometryProfile;

typedef enum OSGeometryRevolutionAxis {
    OS_GEOMETRY_REVOLUTION_HORIZONTAL = 0,
    OS_GEOMETRY_REVOLUTION_VERTICAL = 1
} OSGeometryRevolutionAxis;

typedef enum OSGeometryLinearAxis {
    OS_GEOMETRY_AXIS_X = 0,
    OS_GEOMETRY_AXIS_Y = 1,
    OS_GEOMETRY_AXIS_Z = 2
} OSGeometryLinearAxis;

typedef struct OSGeometryMesh {
    double *positions;
    double *normals;
    uint32_t *indices;
    size_t vertex_count;
    size_t index_count;
    double *edge_positions;
    size_t edge_vertex_count;
    double volume;
    double *vertex_positions;
    size_t topology_vertex_count;
    uint32_t *edge_ids; /* edge_vertex_count / 2 entries */
    uint32_t *triangle_face_ids; /* index_count / 3 entries; transient mesh face IDs */
} OSGeometryMesh;

int32_t os_geometry_build_extrusion(
    int32_t plane,
    int32_t profile,
    int32_t polygon_sides,
    double start_u,
    double start_v,
    double end_u,
    double end_v,
    double depth,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity
);

int32_t os_geometry_build_revolution(
    int32_t plane,
    int32_t profile,
    int32_t polygon_sides,
    double start_u,
    double start_v,
    double end_u,
    double end_v,
    int32_t axis,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity
);

int32_t os_geometry_build_cut_extrusion(
    int32_t plane,
    int32_t base_profile,
    int32_t base_polygon_sides,
    double base_start_u,
    double base_start_v,
    double base_end_u,
    double base_end_v,
    double base_depth,
    int32_t cut_profile,
    int32_t cut_polygon_sides,
    double cut_start_u,
    double cut_start_v,
    double cut_end_u,
    double cut_end_v,
    double cut_depth,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity
);

int32_t os_geometry_build_revolved_cut(
    int32_t plane,
    int32_t base_profile,
    int32_t base_polygon_sides,
    double base_start_u,
    double base_start_v,
    double base_end_u,
    double base_end_v,
    double base_depth,
    int32_t cut_profile,
    int32_t cut_polygon_sides,
    double cut_start_u,
    double cut_start_v,
    double cut_end_u,
    double cut_end_v,
    int32_t axis,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity
);

int32_t os_geometry_build_linear_pattern(
    int32_t plane,
    int32_t profile,
    int32_t polygon_sides,
    double start_u,
    double start_v,
    double end_u,
    double end_v,
    double depth,
    int32_t axis,
    int32_t instance_count,
    double spacing,
    double linear_deflection,
    OSGeometryMesh *output,
    char *error_message,
    size_t error_capacity
);

/* Parameter ABI v1: each feature contains 33 doubles, followed by four hole values
   when modifier_kind=3. Indices: kind(0 extrude/1 revolve), plane, profile, sides,
   start_u,start_v,end_u,end_v,depth,second_depth,start_offset,reversed,midplane,
   revolution_axis,angle_degrees,second_angle,wall_thickness,cap_thickness,through_all,
   from_base_end,custom_support,origin[3],u[3],v[3],normal[3].
   Extended profile payloads appended after index 32:
     - OS_GEOMETRY_SLOT (5): +3 [arc_cx, arc_cy, arc_sweep] (total 36)
     - OS_GEOMETRY_ROTATED_RECTANGLE (6): +8 [x0,y0, x1,y1, x2,y2, x3,y3] (total 41)
     - OS_GEOMETRY_ELLIPSE (7): +4 [minor_x, minor_y, major_r, minor_r] (total 37)
     - OS_GEOMETRY_COMPOSITE_LOOP (8): +[loop_count, loop0_seg_count, 7-double seg records..., ...]
       each segment record: [kind(0=line, 1=arc), x0, y0, x1, y1, radius_or_0, sweep_or_0]
   modifier_kind: 0 none, 1 cut, 2 array([axis,count,spacing] or [axis,count,spacing,sign,axis2,count2,spacing2,sign2]), 3 holes (37 doubles
   per position; appended values: type,head_diameter,head_depth,countersink_angle),
   4 ordered records [kind,count,payload...], 5 additive profile (33+ doubles).
   Ordered records accept kinds 1,2,3,5; nested history records are rejected.
   Every call rebuilds and validates exact B-Rep before returning a display mesh. */
int32_t os_geometry_build_features(const double *base, size_t base_count,
    const double *modifier, size_t modifier_count, int32_t modifier_kind,
    double linear_deflection, OSGeometryMesh *output, char *error_message, size_t error_capacity);

typedef struct OSFaceRefInput {
    uint8_t feature_uuid[16];
    int32_t role;
    int32_t sub_index;
} OSFaceRefInput;

typedef struct OSFaceDescriptor {
    uint32_t face_id;
    uint8_t feature_uuid[16];
    int32_t role;
    int32_t sub_index;
    int32_t split_count;
    int32_t is_planar;
    double origin[3];
    double u[3];
    double v[3];
    double normal[3];
    double centroid[3];
    double area;
} OSFaceDescriptor;

typedef struct OSFeatureStepStatus {
    uint8_t feature_uuid[16];
    int32_t status_code; /* 0=ok, 1=suppressed, 2=support_missing, 3=support_split, 4=support_nonplanar, 5=geometry_error */
    char error_message[256];
} OSFeatureStepStatus;

typedef struct OSHistoryStep {
    uint8_t feature_uuid[16];
    int32_t kind; /* 0=bossExtrude, 1=bossRevolve, 2=cutExtrude, 3=cutRevolve, 4=holeWizard, 5=linearPattern */
    int32_t suppressed;
    int32_t has_support_ref;
    OSFaceRefInput support_ref;
    const double *params;
    size_t param_count;
    const double *hole_params;
    size_t hole_param_count;
    const double *pattern_params;
    size_t pattern_param_count;
} OSHistoryStep;

typedef struct OSFeatureEvaluationResult {
    OSGeometryMesh mesh;
    OSFaceDescriptor *face_descriptors;
    size_t face_descriptor_count;
    OSFeatureStepStatus *step_statuses;
    size_t step_count;
    int32_t failed_feature_index; /* -1 if none */
} OSFeatureEvaluationResult;

typedef struct OSImportedBRepResult {
    OSGeometryMesh mesh;
    OSFaceDescriptor *face_descriptors;
    size_t face_descriptor_count;
    uint8_t *brep_data;
    size_t brep_size;
    int32_t solid_count;
    int32_t shell_count;
    uint32_t *face_rgb; /* optional sRGB by face occurrence, 0xffffffff = unset */
} OSImportedBRepResult;

int32_t os_geometry_evaluate_history(
    const OSHistoryStep *steps, size_t step_count,
    const uint8_t * const *imported_breps, const size_t *imported_brep_sizes,
    const uint8_t *imported_uuids_16, size_t imported_count,
    double linear_deflection,
    OSFeatureEvaluationResult *output, char *error_message, size_t error_capacity);
void os_geometry_evaluation_free(OSFeatureEvaluationResult *result);

int32_t os_geometry_import_step(
    const char *path, double linear_deflection,
    OSImportedBRepResult *output, char *error_message, size_t error_capacity);
int32_t os_geometry_import_iges(
    const char *path, double linear_deflection,
    OSImportedBRepResult *output, char *error_message, size_t error_capacity);
int32_t os_geometry_export_step(
    const OSHistoryStep *steps, size_t step_count,
    const uint8_t * const *imported_breps, const size_t *imported_brep_sizes,
    const uint8_t *imported_uuids_16, size_t imported_count,
    const char *path, char *error_message, size_t error_capacity);
int32_t os_geometry_export_iges(
    const OSHistoryStep *steps, size_t step_count,
    const uint8_t * const *imported_breps, const size_t *imported_brep_sizes,
    const uint8_t *imported_uuids_16, size_t imported_count,
    const char *path, char *error_message, size_t error_capacity);
int32_t os_geometry_tessellate_brep(
    const uint8_t *brep_bytes, size_t brep_len, double linear_deflection,
    OSGeometryMesh *output, char *error_message, size_t error_capacity);
void os_geometry_imported_free(OSImportedBRepResult *result);

void os_geometry_mesh_free(OSGeometryMesh *mesh);
const char *os_geometry_version(void);

#if defined(__cplusplus)
}
#endif

#endif

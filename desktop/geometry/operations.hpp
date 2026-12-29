#pragma once

#include <TopoDS_Shape.hxx>
#include <array>
#include <iosfwd>
#include <vector>
#include <TopoDS_Face.hxx>
#include <TopoDS_Edge.hxx>
#include <gp_Pln.hxx>
#include <gp_Pnt.hxx>

class GProp_GProps;
class gp_GTrsf;

namespace opensolid_desktop {
// Codes beyond OSHistoryStep's shared ABI are private to the desktop worker.
constexpr int blindHoles = 6;
constexpr int filletEdges = 7;
constexpr int chamferEdges = 8;
constexpr int hollowSolid = 9;
constexpr int outputFrame = 10;
constexpr int surfaceBody = 11;
constexpr int independentExtrude = 12;
constexpr int independentRevolve = 13;
constexpr int ruledBody = 14;
constexpr int pipeBody = 15;
constexpr int splineBody = 16;
constexpr int scaleAll = 17;
constexpr int mirrorAll = 18;
constexpr int moveCopyAll = 19;
constexpr int combineAll = 20;
constexpr int multiHollowSolid = 21;
constexpr int circularLoftBody = 22;
constexpr int stationFilletEdges = 23;
constexpr int knitSolidBody = 24;
constexpr int normalWallBody = 25;
constexpr int scopedBodies = 26;
constexpr int assemblyPrism = 27;
constexpr int faceDraft = 28;
constexpr int domeFace = 29;
constexpr int ribBody = 30;
constexpr int faceImprint = 31;
constexpr int threadBody = 32;
constexpr int radialHollowSolid = 33;
constexpr int directFaceEdit = 34;
constexpr int lastKind = directFaceEdit;

TopoDS_Shape directFaces(const TopoDS_Shape &base,const std::vector<double> &p);

TopoDS_Shape threadSolid(const TopoDS_Shape &base, const std::vector<double> &p);

TopoDS_Shape imprint(const TopoDS_Shape &base, const std::vector<double> &p);

TopoDS_Shape frameSweepTool(const std::vector<double> &p);
TopoDS_Shape convexDraftTool(const std::vector<double> &p);
TopoDS_Shape ruledTool(const std::vector<double> &p);
TopoDS_Shape nextPlaneTool(const TopoDS_Shape &base, const std::vector<double> &p);
TopoDS_Shape ribSolid(const TopoDS_Shape &base, const std::vector<double> &p);

TopoDS_Shape combine(const TopoDS_Shape &base, const TopoDS_Shape &body, double mode);
TopoDS_Shape domeFaces(const TopoDS_Shape &base, const std::vector<double> &p);

TopoDS_Shape draftFaces(const TopoDS_Shape &base, const std::vector<double> &p);

std::vector<TopoDS_Shape> materialBodies(const TopoDS_Shape &base, const std::vector<double> &parameters);
TopoDS_Shape editBodies(const TopoDS_Shape &base, const std::vector<double> &parameters);

gp_Pnt exactCenter(const TopoDS_Shape &shape);

TopoDS_Shape circularLoft(const std::vector<double> &parameters);

TopoDS_Face planarProfileFace(const std::vector<double> &parameters);
TopoDS_Shape splineSolid(const TopoDS_Shape &base, const std::vector<double> &parameters);

TopoDS_Shape pipeSolid(const std::vector<double> &parameters);

TopoDS_Shape ruledSolid(const std::vector<double> &parameters);

TopoDS_Shape normalWall(const std::vector<double> &parameters);

// Use the same integrations as the STEP/IGES round trip.
double solidVolume(const TopoDS_Shape &shape);
TopoDS_Shape stretchBody(const TopoDS_Shape &solid, const gp_GTrsf &stretch);
bool trimmedPatchArea(const TopoDS_Face &face, double &result);
double patchArea(const TopoDS_Face &face);
bool addPatchMoments(const TopoDS_Face &face, const gp_Pnt &pivot, GProp_GProps &volume);
bool offsetWallMoments(const TopoDS_Shape &local, std::array<double,10> &out);
double sheetArea(const TopoDS_Shape &shape);
TopoDS_Shape openSurface(const TopoDS_Shape &imported, const std::vector<double> &parameters);
TopoDS_Shape readSplineSheet(std::istream &in, size_t length);
TopoDS_Shape knitSolid(const std::vector<double> &parameters);
TopoDS_Shape group(const std::vector<TopoDS_Shape> &shapes);
TopoDS_Shape splitFreeSheets(TopoDS_Shape &base);
// A reflected placement can leave the plane axis opposite to dU x dV.
// Factor in both the surface coordinate system and the face orientation.
inline gp_Dir planeNormal(const gp_Pln &plane, const TopoDS_Face &face) {
    auto n = plane.Axis().Direction();
    if (!plane.Direct()) n.Reverse();
    if (face.Orientation() == TopAbs_REVERSED) n.Reverse();
    return n;
}

TopoDS_Shape hollow(const TopoDS_Shape &base, int kind, const std::vector<double> &parameters);

TopoDS_Shape stationFillet(const TopoDS_Shape &base, const std::vector<double> &parameters);
TopoDS_Shape rootFillet(const TopoDS_Shape &base, const TopoDS_Edge &edge,
                        const TopoDS_Face &flat, const TopoDS_Face &wall, double radius);
TopoDS_Shape detail(const TopoDS_Shape &base, int kind, const std::vector<double> &parameters);
TopoDS_Shape apply(const TopoDS_Shape &base, int kind, const std::vector<double> &parameters);
} // namespace opensolid_desktop

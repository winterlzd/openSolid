#include "opensolid_geometry.h"

#include <cmath>
#include <array>
#include <vector>
#include <algorithm>
#include <cstdlib>
#include <cstring>
#include <iostream>
#include <string>

namespace {

void require(bool condition, const std::string &message) {
    if (!condition) {
        std::cerr << "FAIL: " << message << '\n';
        std::exit(1);
    }
}

OSGeometryMesh build(int32_t plane, int32_t profile, double u0, double v0, double u1, double v1, double depth) {
    OSGeometryMesh mesh{};
    char error[256]{};
    const auto status = os_geometry_build_extrusion(plane, profile, 0, u0, v0, u1, v1, depth, 0.01, &mesh, error, sizeof(error));
    require(status == 0, std::string("构建几何失败：") + error);
    require(mesh.positions != nullptr && mesh.normals != nullptr && mesh.indices != nullptr, "三角网格缓冲区缺失");
    require(mesh.vertex_count > 0 && mesh.index_count > 0 && mesh.index_count % 3 == 0, "三角网格数量无效");
    require(mesh.edge_positions != nullptr && mesh.edge_vertex_count > 0, "实体边线缓冲区缺失");
    for (size_t i = 0; i < mesh.index_count; ++i) require(mesh.indices[i] < mesh.vertex_count, "三角索引越界");
    for (size_t i = 0; i < mesh.vertex_count; ++i) {
        const double nx = mesh.normals[i * 3];
        const double ny = mesh.normals[i * 3 + 1];
        const double nz = mesh.normals[i * 3 + 2];
        require(std::isfinite(nx + ny + nz), "法线含非有限数");
        require(std::abs(std::sqrt(nx * nx + ny * ny + nz * nz) - 1.0) < 1e-9, "法线未归一化");
    }
    require(mesh.volume > 0, "实体体积必须为正");
    return mesh;
}

void testRectanglesAndCirclesOnEveryPlane() {
    for (int32_t plane = OS_GEOMETRY_FRONT; plane <= OS_GEOMETRY_RIGHT; ++plane) {
        auto rectangle = build(plane, OS_GEOMETRY_RECTANGLE, -2, -1, 2, 1, 3);
        require(std::abs(rectangle.volume - 24.0) < 1e-6, "矩形拉伸体积不符");
        os_geometry_mesh_free(&rectangle);

        auto circle = build(plane, OS_GEOMETRY_CIRCLE, 0, 0, 1, 0, 2);
        require(std::abs(circle.volume - 2.0 * std::acos(-1.0)) < 0.02, "圆形拉伸体积不符");
        os_geometry_mesh_free(&circle);
    }
}

void testPolygonExtrusionOnEveryPlane() {
    constexpr int32_t sides = 5;
    const double expected = (static_cast<double>(sides) / 2.0) * 2.0 * 1.0 *
        std::sin(2.0 * std::acos(-1.0) / sides) * 3.0;
    for (int32_t plane = OS_GEOMETRY_FRONT; plane <= OS_GEOMETRY_RIGHT; ++plane) {
        OSGeometryMesh mesh{};
        char error[256]{};
        const auto status = os_geometry_build_extrusion(
            plane, OS_GEOMETRY_POLYGON, sides, -2, -1, 2, 1, 3, 0.01,
            &mesh, error, sizeof(error));
        require(status == 0, std::string("多边形拉伸失败：") + error);
        require(std::abs(mesh.volume - expected) < 1e-6, "多边形拉伸体积不符");
        require(mesh.index_count > 0 && mesh.index_count % 3 == 0, "多边形三角网格无效");
        os_geometry_mesh_free(&mesh);
    }
}

void testSlotExtrusion() {
    auto makeSlot=[](bool curved) {
        std::array<double,36> p{};
        p[0]=0; p[1]=OS_GEOMETRY_FRONT; p[2]=OS_GEOMETRY_SLOT; p[3]=1;
        p[4]=curved ? 2 : -1; p[5]=0;
        p[6]=curved ? 0 : 1; p[7]=curved ? 2 : 0;
        p[8]=2; p[13]=OS_GEOMETRY_REVOLUTION_VERTICAL; p[14]=360;
        if (curved) { p[33]=0; p[34]=0; p[35]=std::acos(-1.0)/2; }
        return p;
    };
    for (bool curved : {false,true}) {
        auto parameters=makeSlot(curved);
        OSGeometryMesh mesh{}; char error[256]{};
        require(os_geometry_build_features(parameters.data(),parameters.size(),nullptr,0,0,0.01,&mesh,error,sizeof(error)) == 0,
                std::string("槽口拉伸失败：")+error);
        const double expected=curved ? 2*(std::acos(-1.0)+std::acos(-1.0)/4) : 2*(2+std::acos(-1.0)/4);
        require(std::abs(mesh.volume-expected)<0.03,"槽口拉伸体积不符");
        os_geometry_mesh_free(&mesh);
    }
    auto shortParameters=makeSlot(false);
    OSGeometryMesh invalid{}; char error[256]{};
    require(os_geometry_build_features(shortParameters.data(),33,nullptr,0,0,0.01,&invalid,error,sizeof(error)) != 0,
            "缺少槽口扩展参数时必须拒绝构建");
    os_geometry_mesh_free(&invalid);
}

void testInvalidProfilesAndDepth() {
    OSGeometryMesh mesh{};
    char error[256]{};
    require(os_geometry_build_extrusion(OS_GEOMETRY_FRONT, OS_GEOMETRY_RECTANGLE, 0, 1, 1, 1, 2, 1, 0.01, &mesh, error, sizeof(error)) != 0,
            "退化矩形应返回错误");
    require(std::string(error).find("轮廓") != std::string::npos, "退化矩形应返回可读错误");
    require(mesh.positions == nullptr, "失败时不得泄漏部分网格");
    require(os_geometry_build_extrusion(OS_GEOMETRY_FRONT, OS_GEOMETRY_CIRCLE, 0, 0, 0, 1, 0, 0, 0.01, &mesh, error, sizeof(error)) != 0,
            "零深度应返回错误");
    require(os_geometry_build_extrusion(99, OS_GEOMETRY_RECTANGLE, 0, 0, 0, 1, 1, 1, 0.01, &mesh, error, sizeof(error)) != 0,
            "未知平面应返回错误");
}

void testRevolutionsOnEveryPlane() {
    for (int32_t plane = OS_GEOMETRY_FRONT; plane <= OS_GEOMETRY_RIGHT; ++plane) {
        OSGeometryMesh mesh{};
        char error[256]{};
        const auto status = os_geometry_build_revolution(
            plane, OS_GEOMETRY_RECTANGLE, 0, 1, -1, 2, 1,
            OS_GEOMETRY_REVOLUTION_VERTICAL, 0.01, &mesh, error, sizeof(error));
        require(status == 0, std::string("旋转矩形失败：") + error);
        require(std::abs(mesh.volume - 6.0 * std::acos(-1.0)) < 1e-6, "旋转矩形体积不符");
        require(mesh.index_count > 0 && mesh.index_count % 3 == 0, "旋转结果三角网格无效");
        for (size_t i = 0; i < mesh.index_count; ++i) require(mesh.indices[i] < mesh.vertex_count, "旋转结果三角索引越界");
        os_geometry_mesh_free(&mesh);

        const auto circleStatus = os_geometry_build_revolution(
            plane, OS_GEOMETRY_CIRCLE, 0, 2, 0, 2.5, 0,
            OS_GEOMETRY_REVOLUTION_VERTICAL, 0.01, &mesh, error, sizeof(error));
        require(circleStatus == 0, std::string("旋转圆形失败：") + error);
        require(std::abs(mesh.volume - std::acos(-1.0) * std::acos(-1.0)) < 0.02, "旋转圆形环体积不符");
        os_geometry_mesh_free(&mesh);
    }
}

void testInvalidRevolutionProfileAndAxis() {
    OSGeometryMesh mesh{};
    char error[256]{};
    require(os_geometry_build_revolution(
                OS_GEOMETRY_FRONT, OS_GEOMETRY_RECTANGLE, 0, -1, -1, 1, 1,
                OS_GEOMETRY_REVOLUTION_VERTICAL, 0.01, &mesh, error, sizeof(error)) != 0,
            "跨越旋转轴的轮廓应返回错误");
    require(mesh.positions == nullptr, "旋转失败时不得泄漏部分网格");
    require(os_geometry_build_revolution(
                OS_GEOMETRY_FRONT, OS_GEOMETRY_RECTANGLE, 0, 1, -1, 2, 1,
                99, 0.01, &mesh, error, sizeof(error)) != 0,
            "未知旋转轴应返回错误");
}

void testExtrudedCutOnEveryPlane() {
    for (int32_t plane = OS_GEOMETRY_FRONT; plane <= OS_GEOMETRY_RIGHT; ++plane) {
        OSGeometryMesh mesh{};
        char error[256]{};
        const auto status = os_geometry_build_cut_extrusion(
            plane,
            OS_GEOMETRY_RECTANGLE, 0, -2, -2, 2, 2, 3,
            OS_GEOMETRY_RECTANGLE, 0, -1, -1, 1, 1, 1,
            0.01, &mesh, error, sizeof(error));
        require(status == 0, std::string("拉伸切除失败：") + error);
        require(mesh.volume > 0 && std::abs(mesh.volume - 44.0) < 1e-6, "拉伸切除体积不符");
        require(mesh.positions != nullptr && mesh.normals != nullptr && mesh.indices != nullptr, "切除结果网格缓冲区缺失");
        require(mesh.vertex_count > 0 && mesh.index_count > 0 && mesh.index_count % 3 == 0, "切除结果网格无效");
        for (size_t i = 0; i < mesh.index_count; ++i) require(mesh.indices[i] < mesh.vertex_count, "切除结果三角索引越界");
        for (size_t i = 0; i < mesh.vertex_count; ++i) {
            const double nx = mesh.normals[i * 3];
            const double ny = mesh.normals[i * 3 + 1];
            const double nz = mesh.normals[i * 3 + 2];
            require(std::isfinite(nx + ny + nz), "切除结果法线含非有限数");
            require(std::abs(std::sqrt(nx * nx + ny * ny + nz * nz) - 1.0) < 1e-9, "切除结果法线未归一化");
        }
        os_geometry_mesh_free(&mesh);
    }
}

void testInvalidCutDepthAndDisjointProfile() {
    OSGeometryMesh mesh{};
    char error[256]{};
    require(os_geometry_build_cut_extrusion(
                OS_GEOMETRY_FRONT,
                OS_GEOMETRY_RECTANGLE, 0, -2, -2, 2, 2, 3,
                OS_GEOMETRY_CIRCLE, 0, 0, 0, 1, 0, 0,
                0.01, &mesh, error, sizeof(error)) != 0,
            "零切除深度应返回错误");
    require(mesh.positions == nullptr, "切除失败时不得泄漏部分网格");
    require(os_geometry_build_cut_extrusion(
                OS_GEOMETRY_FRONT,
                OS_GEOMETRY_RECTANGLE, 0, -2, -2, 2, 2, 3,
                OS_GEOMETRY_CIRCLE, 0, 10, 10, 11, 10, 1,
                0.01, &mesh, error, sizeof(error)) != 0,
            "与实体不相交的切除轮廓应返回错误");
}

void testRevolvedCut() {
    OSGeometryMesh mesh{};
    char error[256]{};
    const auto status = os_geometry_build_revolved_cut(
        OS_GEOMETRY_FRONT,
        OS_GEOMETRY_RECTANGLE, 0, -2, -2, 2, 2, 3,
        OS_GEOMETRY_CIRCLE, 0, 1, 0, 1.5, 0,
        OS_GEOMETRY_REVOLUTION_VERTICAL, 0.01,
        &mesh, error, sizeof(error));
    require(status == 0, std::string("旋转切除失败：") + error);
    require(mesh.volume > 0 && mesh.volume < 48.0, "旋转切除应减少基体体积");
    require(mesh.index_count > 0 && mesh.index_count % 3 == 0, "旋转切除三角网格无效");
    for (size_t index = 0; index < mesh.index_count; ++index) {
        require(mesh.indices[index] < mesh.vertex_count, "旋转切除三角索引越界");
    }
    os_geometry_mesh_free(&mesh);
}

void testLinearPatternOnEveryAxis() {
    for (int32_t axis = OS_GEOMETRY_AXIS_X; axis <= OS_GEOMETRY_AXIS_Z; ++axis) {
        OSGeometryMesh mesh{};
        char error[256]{};
        const auto status = os_geometry_build_linear_pattern(
            OS_GEOMETRY_FRONT, OS_GEOMETRY_RECTANGLE, 0,
            -1, -1, 1, 1, 3,
            axis, 3, 5, 0.01, &mesh, error, sizeof(error));
        require(status == 0, std::string("线性阵列失败：") + error);
        require(std::abs(mesh.volume - 36.0) < 1e-6, "线性阵列实例体积之和不符");
        require(mesh.index_count > 0 && mesh.index_count % 3 == 0, "线性阵列三角网格无效");
        for (size_t index = 0; index < mesh.index_count; ++index) {
            require(mesh.indices[index] < mesh.vertex_count, "线性阵列三角索引越界");
        }
        os_geometry_mesh_free(&mesh);
    }
}

void testRegularPolygonProfiles() {
    const double pi = std::acos(-1.0);
    for (int32_t plane = 0; plane < 3; ++plane) {
        for (int32_t sides : {3, 6, 40}) {
            for (int32_t profile : {OS_GEOMETRY_REGULAR_POLYGON, OS_GEOMETRY_INSCRIBED_POLYGON}) {
                const double angle = pi/7;
                const double radius = profile == OS_GEOMETRY_INSCRIBED_POLYGON ? 1/std::cos(pi/sides) : 1;
                const double area = sides*radius*radius*std::sin(2*pi/sides)/2;
                OSGeometryMesh mesh{};
                char error[256]{};
                auto status = os_geometry_build_extrusion(plane,profile,sides,4,2,4+std::cos(angle),2+std::sin(angle),3,0.01,&mesh,error,sizeof(error));
                require(status == 0,std::string("正多边形拉伸失败：")+error);
                require(std::abs(mesh.volume-area*3) < 1e-6,"正多边形角度／定义圆拉伸体积不符");
                os_geometry_mesh_free(&mesh);
                status = os_geometry_build_revolution(plane,profile,sides,4,2,4+std::cos(angle),2+std::sin(angle),OS_GEOMETRY_REVOLUTION_VERTICAL,0.01,&mesh,error,sizeof(error));
                require(status == 0,std::string("正多边形旋转失败：")+error);
                require(std::abs(mesh.volume-area*8*pi) < 1e-5,"正多边形旋转体积不符");
                os_geometry_mesh_free(&mesh);
                status = os_geometry_build_cut_extrusion(plane,OS_GEOMETRY_RECTANGLE,0,-3,-3,3,3,3,profile,sides,0,0,std::cos(angle),std::sin(angle),2,0.01,&mesh,error,sizeof(error));
                require(status == 0,std::string("正多边形切除失败：")+error);
                require(std::abs(mesh.volume-(108-area*2)) < 1e-6,"正多边形切除体积不符");
                os_geometry_mesh_free(&mesh);
            }
        }
    }
    for (int32_t sides : {2, 41}) {
        OSGeometryMesh mesh{}; char error[256]{};
        require(os_geometry_build_extrusion(0,OS_GEOMETRY_REGULAR_POLYGON,sides,0,0,1,0,1,0.01,&mesh,error,sizeof(error)) != 0,"非法边数应被拒绝");
        os_geometry_mesh_free(&mesh);
    }
}

void testParametricFeatures() {
    using Parameters=std::array<double,33>;
    Parameters base{};
    base[1]=OS_GEOMETRY_FRONT; base[2]=OS_GEOMETRY_RECTANGLE; base[3]=4;
    base[4]=-2; base[5]=-2; base[6]=2; base[7]=2; base[8]=2; base[13]=OS_GEOMETRY_REVOLUTION_VERTICAL; base[14]=360;
    auto buildFeature=[&](const Parameters &p,const std::vector<double> &m={},int kind=0) {
        OSGeometryMesh mesh{}; char error[512]{};
        require(os_geometry_build_features(p.data(),p.size(),m.data(),m.size(),kind,0.01,&mesh,error,sizeof(error)) == 0,std::string("参数化特征失败：")+error);
        return mesh;
    };
    auto checkVolume=[&](const Parameters &p,double expected) {
        auto mesh=buildFeature(p); require(std::abs(mesh.volume-expected)<1e-6,"参数化特征体积错误"); os_geometry_mesh_free(&mesh);
    };
    checkVolume(base,32);
    auto reverse=base; reverse[11]=1;
    auto reversedMesh=buildFeature(reverse);
    for (size_t i=0;i<reversedMesh.vertex_count;++i) require(reversedMesh.positions[i*3+1]<=1e-6,"反向拉伸位于错误一侧");
    os_geometry_mesh_free(&reversedMesh);
    auto symmetric=base; symmetric[12]=1;
    auto mesh=buildFeature(symmetric);
    double minY=1e9,maxY=-1e9;
    for (size_t i=0;i<mesh.vertex_count;++i) { minY=std::min(minY,mesh.positions[i*3+1]); maxY=std::max(maxY,mesh.positions[i*3+1]); }
    require(std::abs(minY+1)<1e-6 && std::abs(maxY-1)<1e-6,"中面拉伸范围错误"); os_geometry_mesh_free(&mesh);
    auto dual=base; dual[9]=1; dual[10]=0.5; checkVolume(dual,48);
    auto thin=base; thin[16]=0.25; checkVolume(thin,(16-3.5*3.5)*2);
    auto capped=thin; capped[17]=0.1; checkVolume(capped,32-3.5*3.5*1.8);
    auto circle=base; circle[2]=OS_GEOMETRY_CIRCLE; circle[4]=0; circle[5]=0; circle[6]=1; circle[7]=0; circle[16]=0.2;
    const double pi=std::acos(-1.0); checkVolume(circle,pi*(1-0.8*0.8)*2);
    for (int plane : {0,1,2}) {
        auto revolve=base; revolve[0]=1; revolve[1]=plane; revolve[4]=2; revolve[5]=0; revolve[6]=3; revolve[7]=1; revolve[14]=90;
        checkVolume(revolve,5*pi/4);
        revolve[11]=1; revolve[15]=90; checkVolume(revolve,5*pi/2);
    }
    auto cut=circle; cut[16]=0; cut[6]=0.2; cut[8]=0.5; cut[11]=1; cut[19]=1;
    mesh=buildFeature(base,std::vector<double>(cut.begin(),cut.end()),1);
    require(std::abs(mesh.volume-(32-pi*0.04*0.5))<1e-6,"盲孔切除体积错误"); os_geometry_mesh_free(&mesh);
    cut[18]=1;
    mesh=buildFeature(base,std::vector<double>(cut.begin(),cut.end()),1);
    require(std::abs(mesh.volume-(32-pi*0.04*2))<1e-6,"贯穿切除体积错误"); os_geometry_mesh_free(&mesh);
    // A hole sketch placed on the actual upper solid face, independent of the base sketch.
    cut[19]=0; cut[20]=1; cut[22]=2; cut[24]=1; cut[29]=1; cut[31]=1;
    auto hole=[&](double u,double type) {
        auto p=cut; p[4]=u; p[6]=u+0.2;
        std::vector<double> data(p.begin(),p.end());
        data.insert(data.end(),{type,0.8,0.3,90}); return data;
    };
    auto holes=hole(-0.6,0),second=hole(0.6,0); holes.insert(holes.end(),second.begin(),second.end());
    mesh=buildFeature(base,holes,3); require(std::abs(mesh.volume-(32-2*pi*0.04*2))<1e-6,"多位置孔体积错误"); os_geometry_mesh_free(&mesh);
    mesh=buildFeature(base,hole(0,1),3); require(std::abs(mesh.volume-(32-pi*0.04*2-pi*(0.16-0.04)*0.3))<1e-6,"柱形沉头体积错误"); os_geometry_mesh_free(&mesh);
    mesh=buildFeature(base,hole(0,2),3); require(std::abs(mesh.volume-(32-pi*0.04*2-pi*0.2*(0.16+0.08-0.08)/3))<1e-6,"锥形沉头体积错误"); os_geometry_mesh_free(&mesh);
    mesh=buildFeature(reverse,{0,3,5},2); require(std::abs(mesh.volume-96)<1e-6,"参数化基体阵列体积错误"); os_geometry_mesh_free(&mesh);
    mesh=buildFeature(base,{0,3,5,-1,2,2,6,1},2); require(std::abs(mesh.volume-192)<1e-6,"双向阵列体积错误"); os_geometry_mesh_free(&mesh);
    // Thin regular polygon offsets preserve exact distance to its sides.
    auto polygon=base; polygon[2]=OS_GEOMETRY_REGULAR_POLYGON; polygon[3]=6; polygon[4]=0; polygon[5]=0; polygon[6]=1; polygon[7]=0; polygon[16]=0.1;
    const double innerRadius=1-0.1/std::cos(pi/6);
    checkVolume(polygon,3*std::sin(pi/3)*(1-innerRadius*innerRadius)*2);
    // A cutting sketch on a perpendicular face is independent of the base plane.
    auto side=cut; side[18]=1; side[20]=1; side[21]=2; side[22]=0; side[23]=0;
    side[24]=0; side[25]=1; side[26]=0; side[27]=0; side[28]=0; side[29]=1; side[30]=1; side[31]=0; side[32]=0;
    side[4]=1; side[5]=0; side[6]=1.2; side[7]=0;
    mesh=buildFeature(base,std::vector<double>(side.begin(),side.end()),1);
    require(std::abs(mesh.volume-(32-pi*0.04*4))<1e-6,"垂直实体面切除体积错误"); os_geometry_mesh_free(&mesh);
    for (auto invalid : {base,thin}) {
        invalid[8]=-1; char error[512]{}; OSGeometryMesh failed{};
        require(os_geometry_build_features(invalid.data(),33,nullptr,0,0,0.01,&failed,error,sizeof(error)) != 0,"负深度应拒绝"); os_geometry_mesh_free(&failed);
    }
    auto oversized=thin; oversized[16]=3; char error[512]{}; OSGeometryMesh failed{};
    require(os_geometry_build_features(oversized.data(),33,nullptr,0,0,0.01,&failed,error,sizeof(error)) != 0,"过大薄壁应拒绝"); os_geometry_mesh_free(&failed);
    auto invalidAngle=base; invalidAngle[0]=1; invalidAngle[4]=2; invalidAngle[6]=3; invalidAngle[14]=300; invalidAngle[15]=90;
    require(os_geometry_build_features(invalidAngle.data(),33,nullptr,0,0,0.01,&failed,error,sizeof(error)) != 0,"超 360° 应拒绝"); os_geometry_mesh_free(&failed);
}

std::array<uint8_t, 16> makeTestUUID(uint8_t tail) {
    std::array<uint8_t, 16> u{0x10,0x20,0x30,0x40,0x50,0x60,0x40,0x00,0x80,0x00,0,0,0,0,0,tail};
    return u;
}

std::vector<double> makeBaseParams(int32_t plane, int32_t profile) {
    std::vector<double> p(33, 0.0);
    p[0] = 0; // extrude
    p[1] = plane;
    p[2] = profile;
    p[3] = 4;
    p[8] = 2.0; // depth
    p[13] = OS_GEOMETRY_REVOLUTION_VERTICAL;
    p[14] = 360.0;
    return p;
}

void testRotatedRectangleAndParallelogram() {
    const double pi = std::acos(-1.0);
    const double theta = pi / 6.0;
    const double c = std::cos(theta), s = std::sin(theta);
    auto rotPt = [&](double x, double y) -> std::pair<double, double> {
        return {x * c - y * s, x * s + y * c};
    };
    auto p0 = rotPt(0, 0), p1 = rotPt(3, 0), p2 = rotPt(3, 2), p3 = rotPt(0, 2);
    auto params = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_ROTATED_RECTANGLE);
    params[8] = 4.0;
    params.insert(params.end(), {p0.first, p0.second, p1.first, p1.second, p2.first, p2.second, p3.first, p3.second});

    OSGeometryMesh mesh{};
    char error[512]{};
    require(os_geometry_build_features(params.data(), params.size(), nullptr, 0, 0, 0.01, &mesh, error, sizeof(error)) == 0,
            std::string("旋转矩形拉伸失败：") + error);
    require(std::abs(mesh.volume - 24.0) < 1e-6, "旋转矩形拉伸体积不符");
    os_geometry_mesh_free(&mesh);

    auto para = makeBaseParams(OS_GEOMETRY_FRONT, OS_GEOMETRY_ROTATED_RECTANGLE);
    para[8] = 5.0;
    para.insert(para.end(), {0, 0, 3, 0, 4, 2, 1, 2});
    require(os_geometry_build_features(para.data(), para.size(), nullptr, 0, 0, 0.01, &mesh, error, sizeof(error)) == 0,
            std::string("平行四边形拉伸失败：") + error);
    require(std::abs(mesh.volume - 30.0) < 1e-6, "平行四边形拉伸体积不符");
    os_geometry_mesh_free(&mesh);
}

void testExactSlotArcsAndEllipse() {
    const double pi = std::acos(-1.0);
    // Exact straight & curved slots should achieve tight volume accuracy (< 1e-5)
    for (bool curved : {false, true}) {
        auto p = makeBaseParams(OS_GEOMETRY_FRONT, OS_GEOMETRY_SLOT);
        p[3] = 1.0;
        p[4] = curved ? 2.0 : -1.0; p[5] = 0.0;
        p[6] = curved ? 0.0 : 1.0;  p[7] = curved ? 2.0 : 0.0;
        p[8] = 2.0;
        if (curved) {
            p.insert(p.end(), {0.0, 0.0, pi / 2.0});
        } else {
            p.insert(p.end(), {0.0, 0.0, 0.0});
        }
        OSGeometryMesh mesh{};
        char error[512]{};
        require(os_geometry_build_features(p.data(), p.size(), nullptr, 0, 0, 0.01, &mesh, error, sizeof(error)) == 0,
                std::string("精确槽口拉伸失败：") + error);
        const double expected = curved ? 2.0 * (pi + pi / 4.0) : 2.0 * (2.0 + pi / 4.0);
        require(std::abs(mesh.volume - expected) < 1e-5, "精确槽口 B-Rep 体积误差过大");
        os_geometry_mesh_free(&mesh);
    }

    // Exact ellipse (major > minor and minor > major swap)
    {
        auto e1 = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_ELLIPSE);
        e1[4] = 1.0; e1[5] = 2.0;
        e1[6] = 4.0; e1[7] = 2.0;
        e1[8] = 4.0;
        e1.insert(e1.end(), {1.0, 4.0, 3.0, 2.0});
        OSGeometryMesh mesh{};
        char error[512]{};
        require(os_geometry_build_features(e1.data(), e1.size(), nullptr, 0, 0, 0.01, &mesh, error, sizeof(error)) == 0,
                std::string("椭圆拉伸失败：") + error);
        require(std::abs(mesh.volume - (24.0 * pi)) < 1e-5, "椭圆拉伸体积不符");
        os_geometry_mesh_free(&mesh);

        auto e2 = makeBaseParams(OS_GEOMETRY_FRONT, OS_GEOMETRY_ELLIPSE);
        e2[4] = 0.0; e2[5] = 0.0;
        e2[6] = 1.5; e2[7] = 0.0;
        e2[8] = 2.0;
        e2.insert(e2.end(), {0.0, 3.0, 1.5, 3.0});
        require(os_geometry_build_features(e2.data(), e2.size(), nullptr, 0, 0, 0.01, &mesh, error, sizeof(error)) == 0,
                std::string("次轴大于主轴椭圆拉伸失败：") + error);
        require(std::abs(mesh.volume - (9.0 * pi)) < 1e-5, "次轴大于主轴椭圆拉伸体积不符");
        os_geometry_mesh_free(&mesh);
    }
}

void testCompositeLoopAndThinWallRejection() {
    const double pi = std::acos(-1.0);
    // Filleted rectangle [0,0]..[6,4] with fillet radius 1.0 at (6,4), plus circular inner hole (r=0.5 at (2,2))
    auto comp = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_COMPOSITE_LOOP);
    comp[8] = 3.0;
    // 2 loops
    comp.push_back(2.0);
    // Outer loop: 5 segments (4 lines + 1 fillet arc)
    comp.push_back(5.0);
    // (0,0)->(6,0)
    comp.insert(comp.end(), {0, 0, 0, 6, 0, 0, 0});
    // (6,0)->(6,3)
    comp.insert(comp.end(), {0, 6, 0, 6, 3, 0, 0});
    // arc (6,3)->(5,4) radius 1.0, sweep +pi/2
    comp.insert(comp.end(), {1, 6, 3, 5, 4, 1.0, pi / 2.0});
    // (5,4)->(0,4)
    comp.insert(comp.end(), {0, 5, 4, 0, 4, 0, 0});
    // (0,4)->(0,0)
    comp.insert(comp.end(), {0, 0, 4, 0, 0, 0, 0});
    // Inner hole loop: 2 semicircle arcs around (2,2) radius 0.5 (CW)
    comp.push_back(2.0);
    comp.insert(comp.end(), {1, 2.5, 2.0, 1.5, 2.0, 0.5, -pi});
    comp.insert(comp.end(), {1, 1.5, 2.0, 2.5, 2.0, 0.5, -pi});

    OSGeometryMesh mesh{};
    char error[512]{};
    require(os_geometry_build_features(comp.data(), comp.size(), nullptr, 0, 0, 0.01, &mesh, error, sizeof(error)) == 0,
            std::string("复合圆角轮廓+内孔拉伸失败：") + error);
    const double expectedArea = 24.0 - (1.0 - pi / 4.0) - (pi * 0.25);
    require(std::abs(mesh.volume - expectedArea * 3.0) < 1e-4, "复合轮廓+内孔体积不符");
    os_geometry_mesh_free(&mesh);

    // Thin-wall rejection check on all 4 non-offsetable profiles
    auto checkThinReject = [](std::vector<double> p, const std::string &label) {
        p[16] = 0.2;
        OSGeometryMesh bad{};
        char err[512]{};
        require(os_geometry_build_features(p.data(), p.size(), nullptr, 0, 0, 0.01, &bad, err, sizeof(err)) != 0,
                label + " 薄壁应被拒绝");
        require(std::string(err).find("暂不支持薄壁特征") != std::string::npos,
                label + " 应返回可读薄壁错误，实际：" + err);
        os_geometry_mesh_free(&bad);
    };
    checkThinReject(comp, "复合轮廓");
    {
        auto rr = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_ROTATED_RECTANGLE);
        rr.insert(rr.end(), {0, 0, 2, 0, 2, 2, 0, 2});
        checkThinReject(rr, "旋转矩形");
    }
    {
        auto el = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_ELLIPSE);
        el[6] = 2; el.insert(el.end(), {0, 1, 2, 1});
        checkThinReject(el, "椭圆");
    }
    {
        auto sl = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_SLOT);
        sl[3] = 1; sl[4] = 0; sl[6] = 2; sl.insert(sl.end(), {0, 0, 0});
        checkThinReject(sl, "槽口");
    }
}

void testHistoryInterleavedAndFaceTracking() {
    const double pi = std::acos(-1.0);
    const auto boss1ID = makeTestUUID(1);
    const auto holeID = makeTestUUID(2);
    const auto boss2ID = makeTestUUID(3);
    const auto patternID = makeTestUUID(4);
    const auto cutID = makeTestUUID(5);

    auto boss1Params = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_RECTANGLE);
    boss1Params[4] = 0; boss1Params[5] = 0; boss1Params[6] = 4; boss1Params[7] = 4; boss1Params[8] = 3.0;

    // Hole on Boss1 endCap at (1, 1), r=0.5 throughAll
    std::vector<double> holeParams(37, 0.0);
    holeParams[0] = 0; holeParams[1] = OS_GEOMETRY_FRONT; holeParams[2] = OS_GEOMETRY_CIRCLE; holeParams[3] = 4;
    holeParams[4] = 1.0; holeParams[5] = 1.0; holeParams[6] = 1.5; holeParams[7] = 1.0;
    holeParams[8] = 1.0; holeParams[11] = 1.0; holeParams[18] = 1.0; holeParams[20] = 1.0;
    holeParams[23] = 3.0; holeParams[24] = 1.0; holeParams[28] = 1.0; holeParams[32] = 1.0;
    holeParams[33] = 0.0; holeParams[34] = 0.8; holeParams[35] = 0.2; holeParams[36] = 90.0;

    // Boss2 [2, 2]..[4, 4] on Boss1 endCap, depth=2
    auto boss2Params = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_RECTANGLE);
    boss2Params[4] = 2.0; boss2Params[5] = 2.0; boss2Params[6] = 4.0; boss2Params[7] = 4.0; boss2Params[8] = 2.0;
    boss2Params[20] = 1.0;
    boss2Params[23] = 3.0; boss2Params[24] = 1.0; boss2Params[28] = 1.0; boss2Params[32] = 1.0;

    // Pattern 2 instances along X spacing 6
    std::vector<double> patternParams{OS_GEOMETRY_AXIS_X, 2.0, 6.0};

    // Cut [0.2, 2.2]..[1.2, 3.2] throughAll from z=10 down on instance 0
    auto cutParams = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_RECTANGLE);
    cutParams[4] = 0.2; cutParams[5] = 2.2; cutParams[6] = 1.2; cutParams[7] = 3.2;
    cutParams[8] = 1.0; cutParams[11] = 1.0; cutParams[18] = 1.0;
    cutParams[20] = 1.0; cutParams[23] = 10.0; cutParams[24] = 1.0; cutParams[28] = 1.0; cutParams[32] = 1.0;

    auto makeStep = [](const std::array<uint8_t, 16> &uid, int32_t kind, const std::vector<double> *p,
                       const std::vector<double> *hp, const std::vector<double> *pp,
                       bool hasRef, const std::array<uint8_t, 16> &refUid, int32_t refRole, int32_t refSub) {
        OSHistoryStep s{};
        std::memcpy(s.feature_uuid, uid.data(), 16);
        s.kind = kind;
        s.has_support_ref = hasRef ? 1 : 0;
        if (hasRef) {
            std::memcpy(s.support_ref.feature_uuid, refUid.data(), 16);
            s.support_ref.role = refRole;
            s.support_ref.sub_index = refSub;
        }
        if (p) { s.params = p->data(); s.param_count = p->size(); }
        if (hp) { s.hole_params = hp->data(); s.hole_param_count = hp->size(); }
        if (pp) { s.pattern_params = pp->data(); s.pattern_param_count = pp->size(); }
        return s;
    };

    std::vector<OSHistoryStep> steps{
        makeStep(boss1ID, 0, &boss1Params, nullptr, nullptr, false, {}, 0, 0),
        makeStep(holeID,  4, nullptr, &holeParams, nullptr, true, boss1ID, 1, 0),
        makeStep(boss2ID, 0, &boss2Params, nullptr, nullptr, true, boss1ID, 1, 0),
        makeStep(patternID, 5, nullptr, nullptr, &patternParams, false, {}, 0, 0),
        makeStep(cutID,   2, &cutParams, nullptr, nullptr, false, {}, 0, 0)
    };

    OSFeatureEvaluationResult res{};
    char error[512]{};
    require(os_geometry_evaluate_history(steps.data(), steps.size(), nullptr, nullptr, nullptr, 0, 0.01, &res, error, sizeof(error)) == 0,
            std::string("有序历史构建失败：") + error);
    require(res.failed_feature_index == -1, "有序历史不应失败");
    require(res.step_count == 5, "步骤状态数量不符");
    for (size_t i = 0; i < res.step_count; ++i) {
        require(res.step_statuses[i].status_code == 0, "步骤状态应为成功");
    }
    require(res.face_descriptor_count > 0 && res.face_descriptors != nullptr, "应返回面描述符");
    // Volume: each instance = 4*4*3 - pi*0.25*3 + 2*2*2 = 56 - 0.75*pi; 2 instances - cut (1*1*3)
    const double expectedVol = 2.0 * (48.0 - 0.75 * pi + 8.0) - 3.0;
    require(std::abs(res.mesh.volume - expectedVol) < 1e-4, "有序历史体积不符");
    os_geometry_evaluation_free(&res);

    // Depth propagation: change Boss1 depth from 3.0 to 7.0; Boss2 sits on Boss1 endCap so max Z must become 9.0!
    boss1Params[8] = 7.0;
    std::vector<OSHistoryStep> depthSteps{
        makeStep(boss1ID, 0, &boss1Params, nullptr, nullptr, false, {}, 0, 0),
        makeStep(boss2ID, 0, &boss2Params, nullptr, nullptr, true, boss1ID, 1, 0)
    };
    require(os_geometry_evaluate_history(depthSteps.data(), depthSteps.size(), nullptr, nullptr, nullptr, 0, 0.01, &res, error, sizeof(error)) == 0,
            "深度更新历史构建失败");
    require(res.failed_feature_index == -1, "深度更新历史不应失败");
    double maxZ = -1e9;
    for (size_t i = 0; i < res.mesh.vertex_count; ++i) {
        maxZ = std::max(maxZ, res.mesh.positions[i * 3 + 2]);
    }
    require(std::abs(maxZ - 9.0) < 1e-6, "修改基体深度后支撑面草图特征未随之上移");
    os_geometry_evaluation_free(&res);

    // Missing face check when Boss1 is suppressed
    depthSteps[0].suppressed = 1;
    require(os_geometry_evaluate_history(depthSteps.data(), depthSteps.size(), nullptr, nullptr, nullptr, 0, 0.01, &res, error, sizeof(error)) == 0,
            "缺失面诊断调用不应崩溃");
    require(res.failed_feature_index == 1, "缺失支撑面应定位到第 1 步");
    require(res.step_statuses[0].status_code == 1, "第 0 步应为抑制状态");
    require(res.step_statuses[1].status_code == 2, "第 1 步应报告 support_missing");
    os_geometry_evaluation_free(&res);

    // Split face check: cut Boss1 across its entire width (x in [0,4], y in [1.5, 2.5], depth=1 from z=7)
    // splitting endCap into 2 disconnected faces!
    auto splitCutParams = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_RECTANGLE);
    splitCutParams[4] = -0.5; splitCutParams[5] = 1.5; splitCutParams[6] = 4.5; splitCutParams[7] = 2.5;
    splitCutParams[8] = 1.0; splitCutParams[11] = 1.0;
    splitCutParams[20] = 1.0; splitCutParams[23] = 7.0; splitCutParams[24] = 1.0; splitCutParams[28] = 1.0; splitCutParams[32] = 1.0;
    const auto splitCutID = makeTestUUID(9);
    std::vector<OSHistoryStep> splitSteps{
        makeStep(boss1ID, 0, &boss1Params, nullptr, nullptr, false, {}, 0, 0),
        makeStep(splitCutID, 2, &splitCutParams, nullptr, nullptr, false, {}, 0, 0),
        makeStep(boss2ID, 0, &boss2Params, nullptr, nullptr, true, boss1ID, 1, 0)
    };
    require(os_geometry_evaluate_history(splitSteps.data(), splitSteps.size(), nullptr, nullptr, nullptr, 0, 0.01, &res, error, sizeof(error)) == 0,
            "分裂面诊断调用不应崩溃");
    require(res.failed_feature_index == 2, "分裂支撑面应定位到第 2 步");
    require(res.step_statuses[2].status_code == 3, "第 2 步应报告 support_split");
    os_geometry_evaluation_free(&res);
}

void testSTEPAndIGESRoundtrip() {
    const auto bossID = makeTestUUID(11);
    const auto cutID = makeTestUUID(12);
    auto boss = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_RECTANGLE);
    boss[4] = 0; boss[5] = 0; boss[6] = 4; boss[7] = 4; boss[8] = 3.0;
    auto cut = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_RECTANGLE);
    cut[4] = 1; cut[5] = 1; cut[6] = 3; cut[7] = 3; cut[8] = 1.0; cut[11] = 1.0; cut[18] = 1.0;
    cut[20] = 1.0; cut[23] = 3.0; cut[24] = 1.0; cut[28] = 1.0; cut[32] = 1.0;

    std::vector<OSHistoryStep> steps(2);
    std::memcpy(steps[0].feature_uuid, bossID.data(), 16);
    steps[0].kind = 0; steps[0].params = boss.data(); steps[0].param_count = boss.size();
    std::memcpy(steps[1].feature_uuid, cutID.data(), 16);
    steps[1].kind = 2; steps[1].params = cut.data(); steps[1].param_count = cut.size();

    const double expectedVolume = 48.0 - 12.0; // 36.0
    char error[512]{};

    // Guard against empty / mesh-only STEP & IGES export
    require(os_geometry_export_step(nullptr, 0, nullptr, nullptr, nullptr, 0, "/tmp/opensolid_empty.step", error, sizeof(error)) != 0,
            "空文档 STEP 导出必须拒绝");
    require(std::string(error).find("STL/OBJ/3MF") != std::string::npos,
            std::string("STEP 空导出提示不符：") + error);
    require(os_geometry_export_iges(nullptr, 0, nullptr, nullptr, nullptr, 0, "/tmp/opensolid_empty.iges", error, sizeof(error)) != 0,
            "空文档 IGES 导出必须拒绝");
    require(std::string(error).find("STL/OBJ/3MF") != std::string::npos,
            std::string("IGES 空导出提示不符：") + error);

    // STEP roundtrip
    const char *stepPath = "/tmp/opensolid_bridge_test.step";
    require(os_geometry_export_step(steps.data(), steps.size(), nullptr, nullptr, nullptr, 0, stepPath, error, sizeof(error)) == 0,
            std::string("STEP 导出失败：") + error);
    OSImportedBRepResult stepImported{};
    require(os_geometry_import_step(stepPath, 0.01, &stepImported, error, sizeof(error)) == 0,
            std::string("STEP 导入失败：") + error);
    require(stepImported.solid_count == 1, "STEP 导入后实体数量应为 1");
    require(stepImported.face_descriptor_count == 10, "STEP 导入后面数量应为 10");
    require(std::abs(stepImported.mesh.volume - expectedVolume) < 1e-4, "STEP 往返体积超出容差");
    require(stepImported.brep_data != nullptr && stepImported.brep_size > 0, "STEP 导入应缓存 B-Rep 字节");

    // Retessellate cached B-Rep bytes
    OSGeometryMesh retess{};
    require(os_geometry_tessellate_brep(stepImported.brep_data, stepImported.brep_size, 0.01, &retess, error, sizeof(error)) == 0,
            std::string("B-Rep 重新网格化失败：") + error);
    require(std::abs(retess.volume - expectedVolume) < 1e-4, "B-Rep 重新网格化体积不符");
    os_geometry_mesh_free(&retess);

    // Boolean cut on imported STEP solid via os_geometry_evaluate_history
    const auto impUUID = makeTestUUID(77);
    const uint8_t *impPtr = stepImported.brep_data;
    const size_t impSize = stepImported.brep_size;
    auto cut2 = makeBaseParams(OS_GEOMETRY_TOP, OS_GEOMETRY_RECTANGLE);
    cut2[4] = 0.0; cut2[5] = 0.0; cut2[6] = 1.0; cut2[7] = 1.0; cut2[8] = 3.0;
    cut2[11] = 1.0; cut2[20] = 1.0; cut2[23] = 3.0; cut2[24] = 1.0; cut2[28] = 1.0; cut2[32] = 1.0;
    OSHistoryStep cutOnImported{};
    std::memcpy(cutOnImported.feature_uuid, cutID.data(), 16);
    cutOnImported.kind = 2; cutOnImported.params = cut2.data(); cutOnImported.param_count = cut2.size();
    OSFeatureEvaluationResult impEval{};
    require(os_geometry_evaluate_history(&cutOnImported, 1, &impPtr, &impSize, impUUID.data(), 1, 0.01, &impEval, error, sizeof(error)) == 0,
            std::string("在导入 STEP 实体上切除失败：") + error);
    require(impEval.failed_feature_index == -1, "导入实体切除不应失败");
    require(std::abs(impEval.mesh.volume - (expectedVolume - 3.0)) < 1e-4, "导入 STEP 实体切除后体积不符");
    os_geometry_evaluation_free(&impEval);
    os_geometry_imported_free(&stepImported);

    // IGES roundtrip
    const char *igesPath = "/tmp/opensolid_bridge_test.igs";
    require(os_geometry_export_iges(steps.data(), steps.size(), nullptr, nullptr, nullptr, 0, igesPath, error, sizeof(error)) == 0,
            std::string("IGES 导出失败：") + error);
    OSImportedBRepResult igesImported{};
    require(os_geometry_import_iges(igesPath, 0.01, &igesImported, error, sizeof(error)) == 0,
            std::string("IGES 导入失败：") + error);
    require(igesImported.solid_count >= 1, "IGES 导入后应包含至少 1 个实体");
    require(igesImported.face_descriptor_count == 10, "IGES 导入后面数量应为 10");
    require(std::abs(igesImported.mesh.volume - expectedVolume) < 1e-4, "IGES 往返体积超出容差");
    os_geometry_imported_free(&igesImported);
}

} // namespace

int main() {
    testParametricFeatures();
    testRectanglesAndCirclesOnEveryPlane();
    testPolygonExtrusionOnEveryPlane();
    testSlotExtrusion();
    testRegularPolygonProfiles();
    testInvalidProfilesAndDepth();
    testRevolutionsOnEveryPlane();
    testInvalidRevolutionProfileAndAxis();
    testExtrudedCutOnEveryPlane();
    testInvalidCutDepthAndDisjointProfile();
    testRevolvedCut();
    testLinearPatternOnEveryAxis();
    testRotatedRectangleAndParallelogram();
    testExactSlotArcsAndEllipse();
    testCompositeLoopAndThinWallRejection();
    testHistoryInterleavedAndFaceTracking();
    testSTEPAndIGESRoundtrip();
    std::cout << "GeometryBridgeTests passed with " << os_geometry_version() << '\n';
    return 0;
}

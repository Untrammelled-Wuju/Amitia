import '../backend_transport/backend_service_api.dart';
import '../backend_transport/role_management_target.dart';
import 'role_authority.dart';

class CharacterDetailService {
  final BackendServiceApi _api;
  final RoleManagementTarget? Function()? _target;

  CharacterDetailService(this._api, {RoleManagementTarget? Function()? target})
    : _target = target;

  Map<String, String>? _headers(
    String? roleAuthority, [
    RoleManagementTarget? target,
  ]) => withRoleManagementTarget(
    roleAuthorityHeaders(roleAuthority),
    target ?? _target?.call(),
  );

  Future<Map<String, dynamic>?> test(String id, String message) async {
    final trimmed = message.trim();
    if (trimmed.isEmpty) {
      throw ArgumentError.value(message, 'message', '测试消息不能为空');
    }
    return _api.post<Map<String, dynamic>>(
      '/api/characters/$id/test',
      data: {'message': trimmed},
      headers: withRoleManagementTarget(null, _target?.call()),
    );
  }

  Future<Map<String, dynamic>?> character(String id) async {
    return _api.get<Map<String, dynamic>>(
      '/api/characters/$id',
      headers: withRoleManagementTarget(null, _target?.call()),
    );
  }

  Future<Map<String, dynamic>?> updateCharacter(
    String id,
    Map<String, dynamic> data, {
    String? roleAuthority,
  }) async {
    return _api.put<Map<String, dynamic>>(
      '/api/characters/$id',
      data: data,
      headers: _headers(roleAuthority),
    );
  }

  Future<Map<String, dynamic>?> uploadAvatar(
    String id,
    String filePath, {
    String? roleAuthority,
  }) async {
    roleAuthorityHeaders(roleAuthority);
    final resp = await _api.postMultipart<Map<String, dynamic>>(
      '/api/characters/$id/avatar',
      files: {
        'avatar': [filePath],
      },
      headers: _headers(roleAuthority),
      fields: {'roleAuthority': ?roleAuthority},
    );
    return resp;
  }
}

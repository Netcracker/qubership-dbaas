package com.netcracker.cloud.dbaas.service;

import com.netcracker.cloud.dbaas.DatabaseType;
import com.netcracker.cloud.dbaas.dto.EnsuredUser;
import com.netcracker.cloud.dbaas.dto.role.Role;
import com.netcracker.cloud.dbaas.dto.v3.GetOrCreateUserRequest;
import com.netcracker.cloud.dbaas.dto.v3.GetOrCreateUserResponse;
import com.netcracker.cloud.dbaas.dto.userrestore.RestoreUsersRequest;
import com.netcracker.cloud.dbaas.dto.v3.UserOperationRequest;
import com.netcracker.cloud.dbaas.entity.pg.*;
import com.netcracker.cloud.dbaas.exceptions.DbNotFoundException;
import com.netcracker.cloud.dbaas.repositories.dbaas.DatabaseRegistryDbaasRepository;
import com.netcracker.cloud.dbaas.repositories.pg.jpa.DatabaseUserRepository;
import com.netcracker.cloud.dbaas.utils.DatabaseBuilder;
import jakarta.persistence.EntityManager;
import lombok.extern.slf4j.Slf4j;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.InjectMocks;
import org.mockito.Mock;
import org.mockito.Mockito;
import org.mockito.junit.jupiter.MockitoExtension;

import java.util.*;

import static com.netcracker.cloud.dbaas.Constants.ROLE;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.ArgumentMatchers.isNull;
import static org.mockito.Mockito.*;

@Slf4j
@ExtendWith(MockitoExtension.class)
class UserServiceTest {

    @InjectMocks
    private UserService userService;
    @Mock
    private DBaaService dBaaService;

    @Mock
    private PasswordEncryption encryption;

    @Mock
    private PhysicalDatabasesService physicalDatabasesService;

    @Mock
    private DatabaseRegistryDbaasRepository databaseRegistryDbaasRepository;

    @Mock
    DatabaseUserRepository databaseUserRepository;

    @Mock
    EntityManager entityManager;

    @Mock
    private ProcessConnectionPropertiesService connectionPropertiesService;

    @BeforeEach
    void setUp() {
        userService.setDBaaService(dBaaService);
    }


    @Test
    void createUserTest() {
        when(dBaaService.getConnectionPropertiesService()).thenReturn(connectionPropertiesService);
        String adapterId = "test-adapter-id";
        String dbName = "test-db-name";
        String phyDbId = "postgresql";
        GetOrCreateUserRequest request = createGetOrCreateUserRequest();

        Database database = createDatabase(request, adapterId, phyDbId, dbName);

        DbaasAdapterRESTClientV2 adapter = spy(new DbaasAdapterRESTClientV2("", "", null, adapterId, Mockito.mock(AdapterActionTrackerClient.class)));
        Map<String, Object> connectionPropertiesForNewUser = new HashMap<>();
        connectionPropertiesForNewUser.put("username", "test-user");
        EnsuredUser ensuredUser = new EnsuredUser(dbName, connectionPropertiesForNewUser,
                Collections.singletonList(new DbResource("someKind", "someName")), true);
        when(physicalDatabasesService.getAdapterByPhysDbId(eq(phyDbId)))
                .thenReturn(adapter);
        DatabaseUser preCreatedUser = new DatabaseUser(request, DatabaseUser.CreationMethod.ON_REQUEST, database);
        preCreatedUser.setStatus(DatabaseUser.Status.CREATING);
        doReturn(ensuredUser)
                .when(adapter).createUser(eq(dbName),
                any(),
                eq(request.getUserRole()),
                eq(request.getUsernamePrefix()));

        GetOrCreateUserResponse getOrCreateUserResponse = userService.createUser(request, database);

        assertNotNull(getOrCreateUserResponse.getUserId());
        assertEquals("test-user", getOrCreateUserResponse.getConnectionProperties().get("username"));
        verify(adapter,
                times(1)).createUser(eq(dbName), any(), eq(request.getUserRole()), eq(request.getUsernamePrefix()));
        verify(databaseUserRepository, times(2)).persist(any(DatabaseUser.class));
        verify(databaseRegistryDbaasRepository).saveAnyTypeLogDb(any());
    }

    @Test
    void testCreateUser_OpensearchDatabaseWithoutName() {
        String resourcePrefix = "dbaas_opensearch_prefix";
        Database database = createOpensearchDatabaseWithoutName(resourcePrefix);
        GetOrCreateUserRequest request = createGetOrCreateUserRequest();
        DbaasAdapter adapter = mock(DbaasAdapter.class);
        EnsuredUser ensuredUser = new EnsuredUser(resourcePrefix, new HashMap<>(Map.of("username", "test-user")),
                List.of(), true);
        when(physicalDatabasesService.getAdapterByPhysDbId(any())).thenReturn(adapter);
        when(adapter.createUser(any(), any(), any(), any())).thenReturn(ensuredUser);
        when(dBaaService.getConnectionPropertiesService()).thenReturn(connectionPropertiesService);

        userService.createUser(request, database);

        verify(adapter).createUser(eq(resourcePrefix), isNull(), eq(request.getUserRole()),
                eq(request.getUsernamePrefix()));
    }

    @Test
    void testRotatePassword_OpensearchDatabaseWithoutName() {
        String resourcePrefix = "dbaas_opensearch_prefix";
        DatabaseUser user = new DatabaseUser();
        user.setDatabase(createOpensearchDatabaseWithoutName(resourcePrefix));
        user.setUserRole(Role.ADMIN.toString());
        user.setConnectionProperties(new HashMap<>(Map.of("username", "test-user")));
        DbaasAdapter adapter = mock(DbaasAdapter.class);
        EnsuredUser ensuredUser = new EnsuredUser(resourcePrefix,
                new HashMap<>(Map.of("username", "test-user", "password", "new-password")), List.of(), true);
        when(physicalDatabasesService.getAdapterByPhysDbId(any())).thenReturn(adapter);
        when(adapter.ensureUser(any(), any(), any(), any())).thenReturn(ensuredUser);
        when(databaseUserRepository.getEntityManager()).thenReturn(entityManager);

        userService.rotatePassword(user);

        verify(adapter).ensureUser(eq("test-user"), isNull(), eq(resourcePrefix), eq(Role.ADMIN.toString()));
    }

    @Test
    void findDatabaseUserTest() {
        UUID userId = UUID.randomUUID();
        DatabaseUser user = new DatabaseUser();
        UserOperationRequest request = createDeleteUserRequest(userId.toString());
        when(databaseUserRepository.findByIdOptional(userId)).thenReturn(Optional.of(user));
        DatabaseUser foundedUser = userService.findUser(request).get();
        assertEquals(foundedUser, user);
    }

    @Test
    void findDatabaseUserTestWhenUserIdIsNull() {
        DatabaseUser user = new DatabaseUser();
        user.setLogicalUserId("test-logical-user-id");
        Database database = new Database();
        database.setId(UUID.randomUUID());
        DatabaseRegistry databaseRegistry = new DatabaseRegistry();
        ArrayList<DatabaseRegistry> databaseRegistries = new ArrayList<DatabaseRegistry>();
        databaseRegistries.add(databaseRegistry);
        database.setDatabaseRegistry(databaseRegistries);
        databaseRegistry.setDatabase(database);
        SortedMap<String, Object> classifier = simpleClassifier();
        UserOperationRequest request = new UserOperationRequest(classifier, "test-logical-user-id", "postgresql", null);
        when(databaseUserRepository.findByLogicalDatabaseId(any())).thenReturn(Collections.singletonList(user));
        when(dBaaService.findDatabaseByClassifierAndType(eq(classifier), eq("postgresql"), eq(true))).thenReturn(databaseRegistry);
        DatabaseUser foundedUser = userService.findUser(request).get();
        assertEquals(foundedUser, user);
    }

    @Test
    void findDatabaseUserTestWhenUserIdIsNullAndDatabaseNotFound() {
        SortedMap<String, Object> classifier = simpleClassifier();
        UserOperationRequest request = new UserOperationRequest(classifier, "test-logical-user-id",
                "postgresql", null);
        when(dBaaService.findDatabaseByClassifierAndType(eq(classifier), eq("postgresql"), eq(true)))
                .thenReturn(null);
        assertThrows(DbNotFoundException.class, () -> userService.findUser(request));
    }

    @Test
    void deleteUserTest() {
        String adapterId = "adapterId";
        DatabaseUser user = new DatabaseUser();
        DatabaseRegistry database = createDatabase(simpleClassifier(), "postgresql", adapterId,
                "username", "test-name");
        database.getResources().add(new DbResource("user", "username"));
        user.setDatabase(database.getDatabase());
        Map<String, Object> cp = new HashMap<>();
        cp.put("username", "username");
        user.setConnectionProperties(cp);
        DbaasAdapterRESTClientV2 adapter = spy(new DbaasAdapterRESTClientV2("", "", null, adapterId, Mockito.mock(AdapterActionTrackerClient.class)));
        when(physicalDatabasesService.getAdapterByPhysDbId(eq(database.getPhysicalDatabaseId()))).thenReturn(adapter);
        doReturn(true).when(adapter).deleteUser(any());
        assertTrue(userService.deleteUser(user));
        verify(databaseUserRepository).delete(user);
        verify(databaseRegistryDbaasRepository).saveAnyTypeLogDb(any());
    }

    @Test
    void RestoreUsersTestWithClassifier(){
        RestoreUsersRequest restoreUsersRequest = createSampleRestoreUsersRequest();
        DatabaseRegistry database = new DatabaseRegistry();
        database.setDatabase(new Database());
        database.setAdapterId("test-id");
        Map<String, Object> cp = new HashMap<>();
        cp.put("username", "username");
        cp.put("password", "password");
        cp.put("role", "admin");

        database.setConnectionProperties(List.of(cp));
        DbaasAdapter adapter = mock(DbaasAdapter.class);
        when(databaseRegistryDbaasRepository.getDatabaseByClassifierAndType(eq(restoreUsersRequest.getClassifier()),
                eq(restoreUsersRequest.getType())))
                .thenReturn(Optional.of(database));
        when(physicalDatabasesService.getAdapterById(eq(database.getAdapterId()))).thenReturn(adapter);
        when(adapter.ensureUser(any(), any(), any(), any())).thenReturn(new EnsuredUser());
        when(databaseUserRepository.getEntityManager()).thenReturn(entityManager);
        assertDoesNotThrow(() -> userService.restoreUsers(restoreUsersRequest));
    }

    @Test
    void RestoreUsersTestWithClassifierDbNotFound(){
        RestoreUsersRequest restoreUsersRequest = createSampleRestoreUsersRequest();
        when(databaseRegistryDbaasRepository.getDatabaseByClassifierAndType(eq(restoreUsersRequest.getClassifier()),
                eq(restoreUsersRequest.getType())))
                .thenReturn(Optional.empty());
        assertThrows(DbNotFoundException.class, () -> userService.restoreUsers(restoreUsersRequest));
    }

    private UserOperationRequest createDeleteUserRequest(String userId) {
        UserOperationRequest req = new UserOperationRequest();
        req.setUserId(userId);
        return req;
    }


    private Database createDatabase(GetOrCreateUserRequest request, String adapterId, String phyDbId, String dbName) {
        Database database = new Database();
        DatabaseRegistry databaseRegistry = new DatabaseRegistry();
        databaseRegistry.setDatabase(database);
        database.setClassifier(request.getClassifier());
        database.setPhysicalDatabaseId("postgresql");
        database.setAdapterId(adapterId);
        database.setPhysicalDatabaseId(phyDbId);
        database.setName(dbName);
        database.setResources(new ArrayList<>());
        database.setConnectionProperties(new ArrayList(Arrays.asList(new HashMap<>())));
        database.setDatabaseRegistry(List.of(databaseRegistry));
        return database;
    }

    private Database createOpensearchDatabaseWithoutName(String resourcePrefix) {
        return new DatabaseBuilder()
                .type(DatabaseType.OPENSEARCH.name())
                .name(null)
                .connectionProperties(List.of(new HashMap<>(Map.of(
                        ROLE, Role.ADMIN.toString(),
                        "resourcePrefix", resourcePrefix))))
                .registry()
                .build();
    }

    private GetOrCreateUserRequest createGetOrCreateUserRequest() {
        SortedMap<String, Object> classifier = simpleClassifier();
        return new GetOrCreateUserRequest(
                classifier,
                "new-logical-user-id",
                "postgresql",
                "postgresql",
                "some-prefix",
                "rw");
    }

    private SortedMap<String, Object> simpleClassifier() {
        return new TreeMap<>() {{
            put("namespace", "test-namespace");
            put("microserviceName", "test-service");
            put("scope", "service");
        }};
    }

    private DatabaseRegistry createDatabase(Map<String, Object> classifier, String type, String adapterId, String username, String dbName) {
        Database database = new Database();
        DatabaseRegistry databaseRegistry = new DatabaseRegistry();
        databaseRegistry.setDatabase(database);
        database.setId(UUID.randomUUID());
        database.setTimeDbCreation(new Date());
        database.setClassifier(new TreeMap<>(classifier));
        database.setType(type);
        database.setConnectionProperties(new ArrayList<>(List.of(new HashMap<String, Object>() {{
            put("username", username);
            put(ROLE, Role.ADMIN.toString());
        }})));
        database.setName(dbName);
        database.setAdapterId(adapterId);
        database.setSettings(new HashMap<String, Object>() {{
            put("setting-one", "value-one");
        }});
        database.setDbState(new DbState(DbState.DatabaseStateStatus.CREATED));
        database.setResources(new LinkedList<>(Arrays.asList(new DbResource("username", username),
                new DbResource("database", dbName))));
        database.setDatabaseRegistry(List.of(databaseRegistry));
        return databaseRegistry;
    }

    private RestoreUsersRequest createSampleRestoreUsersRequest(){
        SortedMap<String, Object> classifier = simpleClassifier();
        return new RestoreUsersRequest(classifier, "postgresql", null);
    }

}

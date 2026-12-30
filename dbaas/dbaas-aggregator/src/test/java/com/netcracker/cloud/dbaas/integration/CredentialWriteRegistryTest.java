package com.netcracker.cloud.dbaas.integration;

import com.netcracker.cloud.dbaas.dto.EnsuredUser;
import com.netcracker.cloud.dbaas.dto.role.Role;
import com.netcracker.cloud.dbaas.dto.userrestore.RestoreUsersRequest;
import com.netcracker.cloud.dbaas.dto.v3.GetOrCreateUserRequest;
import com.netcracker.cloud.dbaas.dto.v3.RestorePasswordRequest;
import com.netcracker.cloud.dbaas.dto.v3.UserOperationRequest;
import com.netcracker.cloud.dbaas.entity.pg.DatabaseUser;
import com.netcracker.cloud.dbaas.entity.pg.PhysicalDatabase;
import com.netcracker.cloud.dbaas.integration.config.PostgresqlContainerResource;
import com.netcracker.cloud.dbaas.repositories.dbaas.DatabaseDbaasRepository;
import com.netcracker.cloud.dbaas.repositories.pg.jpa.DatabaseUserRepository;
import com.netcracker.cloud.dbaas.repositories.pg.jpa.DatabasesRepository;
import com.netcracker.cloud.dbaas.service.DBaaService;
import com.netcracker.cloud.dbaas.service.DbaasAdapter;
import com.netcracker.cloud.dbaas.service.PasswordCipher;
import com.netcracker.cloud.dbaas.service.PhysicalDatabasesService;
import com.netcracker.cloud.dbaas.utils.DatabaseBuilder;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.InjectMock;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.ws.rs.core.MediaType;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import java.util.UUID;
import java.util.concurrent.Executors;

import static com.netcracker.cloud.dbaas.Constants.MICROSERVICE_NAME;
import static com.netcracker.cloud.dbaas.Constants.NAMESPACE;
import static com.netcracker.cloud.dbaas.Constants.ROLE;
import static com.netcracker.cloud.dbaas.Constants.SCOPE;
import static com.netcracker.cloud.dbaas.DbaasApiPath.DATABASES_WITHOUT_NAMESPACE_PATH_V3;
import static com.netcracker.cloud.dbaas.DbaasApiPath.FIND_BY_NAME_PATH;
import static com.netcracker.cloud.dbaas.DbaasApiPath.INTERNAL_PHYSICAL_DATABASES_PATH;
import static com.netcracker.cloud.dbaas.DbaasApiPath.USERS_PATH_V3;
import static com.netcracker.cloud.dbaas.utils.DatabaseBuilder.PG_TYPE;
import static com.netcracker.cloud.dbaas.utils.DatabaseBuilder.TEST_MS;
import static com.netcracker.cloud.dbaas.utils.DatabaseBuilder.TEST_NS;
import static io.restassured.RestAssured.given;
import static jakarta.ws.rs.core.Response.Status.ACCEPTED;
import static jakarta.ws.rs.core.Response.Status.CREATED;
import static jakarta.ws.rs.core.Response.Status.OK;
import static org.hamcrest.Matchers.is;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.argThat;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.ArgumentMatchers.isNull;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@QuarkusTest
@QuarkusTestResource(PostgresqlContainerResource.class)
class CredentialWriteRegistryTest {

    private static final String PHYSICAL_DB_ID = "credential-write-physical-db";
    private static final String ADAPTER_ID = "credential-write-adapter";
    private static final String DATABASE_NAME = "credential-write-db";
    private static final String LOGICAL_USER_ID = "credential-write-logical-user";
    private static final String USERNAME = "test-user";
    private static final String STORED_PASSWORD = "stored-plain-text";
    private static final String ENCRYPTED_STORED_PASSWORD = "enc:stored-plain-text";
    private static final String ROTATED_PASSWORD = "rotated-plain-text";
    private static final String ENCRYPTED_ROTATED_PASSWORD = "enc:rotated-plain-text";
    private static final String ADMIN = Role.ADMIN.toString();

    @InjectMock
    PasswordCipher passwordCipher;
    @InjectMock
    PhysicalDatabasesService physicalDatabasesService;

    @Inject
    DBaaService dBaaService;
    @Inject
    DatabasesRepository databasesRepository;
    @Inject
    DatabaseDbaasRepository databaseDbaasRepository;
    @Inject
    DatabaseUserRepository databaseUserRepository;

    private final DbaasAdapter adapter = mock(DbaasAdapter.class);
    private UUID databaseId;

    @BeforeEach
    void setUp() {
        when(passwordCipher.encrypt(any())).thenAnswer(invocation -> "enc:" + invocation.getArgument(0, String.class));
        when(passwordCipher.decrypt(any())).thenAnswer(invocation -> invocation.getArgument(0, String.class).substring("enc:".length()));
        when(physicalDatabasesService.getAdapterById(ADAPTER_ID)).thenReturn(adapter);
        when(physicalDatabasesService.getAdapterByPhysDbId(PHYSICAL_DB_ID)).thenReturn(adapter);
        when(physicalDatabasesService.getDatabasesByPhysDbAndType(PHYSICAL_DB_ID, PG_TYPE))
                .thenAnswer(invocation -> databaseDbaasRepository.findDatabasesByAdapterIdAndType(ADAPTER_ID, PG_TYPE, false));
        when(physicalDatabasesService.searchInPhysicalDatabaseCache(PHYSICAL_DB_ID)).thenReturn(new PhysicalDatabase());

        var database = new DatabaseBuilder()
                .name(DATABASE_NAME)
                .adapterId(ADAPTER_ID)
                .physicalDatabaseId(PHYSICAL_DB_ID)
                .connectionProperties(List.of(new HashMap<>(storedDatabaseRow())))
                .registry(b -> {
                })
                .build();
        databaseId = database.getId();
        QuarkusTransaction.requiringNew().run(() -> databasesRepository.persist(database));
    }

    @AfterEach
    void cleanUp() {
        QuarkusTransaction.requiringNew().run(() -> {
            databaseUserRepository.findByLogicalDatabaseId(databaseId).forEach(databaseUserRepository::delete);
            databasesRepository.findByIdOptional(databaseId).ifPresent(databasesRepository::delete);
        });
    }

    @Test
    void testRestorePasswords_keepsRegistryEncrypted() {
        when(adapter.restorePasswords(any(), any())).thenReturn(ACCEPTED);

        given().auth().preemptive().basic("cluster-dba", "someDefaultPassword")
                .contentType(MediaType.APPLICATION_JSON)
                .body(restorePasswordRequest())
                .when().post(INTERNAL_PHYSICAL_DATABASES_PATH + "/users/restore-password")
                .then().statusCode(ACCEPTED.getStatusCode());

        verify(adapter).restorePasswords(any(), argThat(properties -> STORED_PASSWORD.equals(properties.getFirst().get("password"))));
        assertEquals(List.of(storedDatabaseRow()), storedDatabaseProperties());
    }

    @Test
    void testRestoreUsers_keepsRegistryEncrypted() {
        given().auth().preemptive().basic("cluster-dba", "someDefaultPassword")
                .contentType(MediaType.APPLICATION_JSON)
                .body(restoreUsersRequest())
                .when().post(USERS_PATH_V3 + "/restore")
                .then().statusCode(OK.getStatusCode());

        verify(adapter).ensureUser(eq(USERNAME), eq(STORED_PASSWORD), any(), eq(ADMIN));
        assertEquals(List.of(storedDatabaseRow()), storedDatabaseProperties());
    }

    @Test
    void testFindByName_withDecryptedPassword_keepsRegistryEncrypted() {
        given().auth().preemptive().basic("cluster-dba", "someDefaultPassword")
                .pathParam("dbname", DATABASE_NAME)
                .queryParam("withDecryptedPassword", true)
                .when().get(DATABASES_WITHOUT_NAMESPACE_PATH_V3 + FIND_BY_NAME_PATH)
                .then().statusCode(OK.getStatusCode())
                .body("[0].connectionProperties[0].password", is(STORED_PASSWORD));

        assertEquals(List.of(storedDatabaseRow()), storedDatabaseProperties());
    }

    @Test
    void testDecryptPassword_worksOnThreadWithoutTransactionOrRequestContext() throws Exception {
        var database = QuarkusTransaction.requiringNew().call(() -> databasesRepository.findById(databaseId));

        try (var executor = Executors.newSingleThreadExecutor()) {
            executor.submit(() -> dBaaService.decryptPassword(database)).get();
        }

        assertEquals(STORED_PASSWORD, database.getConnectionProperties().getFirst().get("password"));
    }

    @Test
    void testGetExistingUser_keepsUserRowEncrypted() {
        var userId = createDatabaseUser(LOGICAL_USER_ID);

        given().auth().preemptive().basic("cluster-dba", "someDefaultPassword")
                .contentType(MediaType.APPLICATION_JSON)
                .body(getOrCreateUserRequest())
                .when().put(USERS_PATH_V3)
                .then().statusCode(OK.getStatusCode())
                .body("connectionProperties.password", is(STORED_PASSWORD));

        assertEquals(Map.of("username", USERNAME, "encryptedPassword", ENCRYPTED_STORED_PASSWORD, "logicalUserId", LOGICAL_USER_ID),
                storedUserProperties(userId));
    }

    @Test
    void testCreateUser_keepsUserRowEncrypted() {
        when(adapter.createUser(eq(DATABASE_NAME), isNull(), eq(ADMIN), isNull()))
                .thenReturn(new EnsuredUser(null, new HashMap<>(Map.of("username", USERNAME, "password", STORED_PASSWORD)), List.of(), true));
        var request = getOrCreateUserRequest();
        request.setUserRole(ADMIN);

        var userId = given().auth().preemptive().basic("cluster-dba", "someDefaultPassword")
                .contentType(MediaType.APPLICATION_JSON)
                .body(request)
                .when().put(USERS_PATH_V3)
                .then().statusCode(CREATED.getStatusCode())
                .body("connectionProperties.password", is(STORED_PASSWORD))
                .extract().jsonPath().getString("userId");

        assertEquals(Map.of("username", USERNAME, "encryptedPassword", ENCRYPTED_STORED_PASSWORD, "logicalUserId", LOGICAL_USER_ID),
                storedUserProperties(UUID.fromString(userId)));
    }

    @Test
    void testRotateUserPassword_keepsUserRowEncrypted() {
        var userId = createDatabaseUser(null);
        when(adapter.ensureUser(eq(USERNAME), isNull(), any(), eq(ADMIN)))
                .thenReturn(new EnsuredUser(null, new HashMap<>(Map.of("username", USERNAME, "password", ROTATED_PASSWORD)), List.of(), true));

        given().auth().preemptive().basic("cluster-dba", "someDefaultPassword")
                .contentType(MediaType.APPLICATION_JSON)
                .body(rotatePasswordRequest(userId))
                .when().post(USERS_PATH_V3 + "/rotate-password")
                .then().statusCode(OK.getStatusCode())
                .body("connectionProperties.password", is(ROTATED_PASSWORD));

        assertEquals(Map.of("username", USERNAME, "encryptedPassword", ENCRYPTED_ROTATED_PASSWORD), storedUserProperties(userId));
    }

    private Map<String, Object> storedDatabaseRow() {
        return Map.of(ROLE, ADMIN, "username", USERNAME, "encryptedPassword", ENCRYPTED_STORED_PASSWORD);
    }

    private List<Map<String, Object>> storedDatabaseProperties() {
        return QuarkusTransaction.requiringNew().call(() -> databasesRepository.findById(databaseId).getConnectionProperties());
    }

    private Map<String, Object> storedUserProperties(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> databaseUserRepository.findById(userId).getConnectionProperties());
    }

    private UUID createDatabaseUser(String logicalUserId) {
        return QuarkusTransaction.requiringNew().call(() -> {
            var user = DatabaseUser.builder()
                    .userId(UUID.randomUUID())
                    .database(databasesRepository.findById(databaseId))
                    .logicalUserId(logicalUserId)
                    .userRole(ADMIN)
                    .creationMethod(DatabaseUser.CreationMethod.ON_REQUEST)
                    .status(DatabaseUser.Status.CREATED)
                    .connectionProperties(new HashMap<>(Map.of("username", USERNAME, "encryptedPassword", ENCRYPTED_STORED_PASSWORD)))
                    .build();
            databaseUserRepository.persist(user);
            return user.getUserId();
        });
    }

    private RestorePasswordRequest restorePasswordRequest() {
        var request = new RestorePasswordRequest();
        request.setPhysicalDbId(PHYSICAL_DB_ID);
        request.setType(PG_TYPE);
        return request;
    }

    private RestoreUsersRequest restoreUsersRequest() {
        var request = new RestoreUsersRequest();
        request.setClassifier(registryClassifier());
        request.setType(PG_TYPE);
        request.setRole(ADMIN);
        return request;
    }

    private GetOrCreateUserRequest getOrCreateUserRequest() {
        var request = new GetOrCreateUserRequest();
        request.setClassifier(registryClassifier());
        request.setType(PG_TYPE);
        request.setLogicalUserId(LOGICAL_USER_ID);
        return request;
    }

    private TreeMap<String, Object> registryClassifier() {
        return new TreeMap<>(Map.of(SCOPE, "service", NAMESPACE, TEST_NS, MICROSERVICE_NAME, TEST_MS));
    }

    private UserOperationRequest rotatePasswordRequest(UUID userId) {
        var request = new UserOperationRequest();
        request.setUserId(userId.toString());
        return request;
    }
}

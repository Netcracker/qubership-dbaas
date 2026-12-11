package com.netcracker.cloud.dbaas.service.event.listener;

import com.netcracker.cloud.dbaas.JdbcUtils;
import com.netcracker.cloud.dbaas.dto.v3.DatabaseCreateRequestV3;
import com.netcracker.cloud.dbaas.entity.pg.DbState;
import com.netcracker.cloud.dbaas.exceptions.AdapterException;
import com.netcracker.cloud.dbaas.integration.config.PostgresqlContainerResource;
import com.netcracker.cloud.dbaas.repositories.dbaas.DatabaseRegistryDbaasRepository;
import com.netcracker.cloud.dbaas.repositories.pg.jpa.DatabaseRegistryRepository;
import com.netcracker.cloud.dbaas.service.DBaaService;
import com.netcracker.cloud.dbaas.service.UserService;
import io.agroal.api.AgroalDataSource;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.QuarkusTestProfile;
import io.quarkus.test.junit.TestProfile;
import io.quarkus.test.junit.mockito.InjectSpy;
import io.restassured.response.Response;
import jakarta.inject.Inject;
import jakarta.ws.rs.core.MediaType;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.PreparedStatement;
import java.time.Duration;
import java.util.*;
import java.util.concurrent.*;
import java.util.stream.IntStream;

import static io.restassured.RestAssured.given;
import static jakarta.ws.rs.core.Response.Status.INTERNAL_SERVER_ERROR;
import static org.awaitility.Awaitility.await;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.doReturn;

@QuarkusTest
@QuarkusTestResource(PostgresqlContainerResource.class)
@TestProfile(RollbackPoolDeadlockTest.SmallPoolProfile.class)
class RollbackPoolDeadlockTest {

    private static final int MAX_POOL_SIZE = 6;
    // PgDatabaseTableListener, PgClassifierTableListener and PgPhysicalDatabaseTableListener each keep one connection.
    private static final int TABLE_LISTENERS = 3;
    private static final int ROLLBACKS_WITH_CONNECTION = MAX_POOL_SIZE - TABLE_LISTENERS;
    private static final int REQUESTS = ROLLBACKS_WITH_CONNECTION + 1;
    private static final int ACQUISITION_TIMEOUT_SECONDS = 5;
    private static final Duration SETUP_TIMEOUT = Duration.ofSeconds(20);

    private static final String MICROSERVICE = "rollback-deadlock-ms";
    private static final String NAMESPACE_PREFIX = "rollback-deadlock-";

    @Inject
    AgroalDataSource dataSource;
    @Inject
    DatabaseRegistryRepository databaseRegistryRepository;
    @Inject
    DatabaseRegistryDbaasRepository databaseRegistryDbaasRepository;
    @InjectSpy
    DBaaService dBaaService;
    @InjectSpy
    UserService userService;
    @ConfigProperty(name = "quarkus.datasource.jdbc.url")
    String jdbcUrl;

    private final CountDownLatch requestsInAdapter = new CountDownLatch(REQUESTS);
    private final CountDownLatch releaseAdapter = new CountDownLatch(1);
    private final CountDownLatch rollbacksHoldingConnection = new CountDownLatch(ROLLBACKS_WITH_CONNECTION);
    private final CountDownLatch releaseRollbacks = new CountDownLatch(1);

    @BeforeEach
    void setUp() {
        doReturn(true).when(dBaaService).isAdapterExists(any(), any(), any());
        doAnswer(invocation -> {
            requestsInAdapter.countDown();
            releaseAdapter.await(1, TimeUnit.MINUTES);
            throw new AdapterException(INTERNAL_SERVER_ERROR.getStatusCode(), "request timed out");
        }).when(dBaaService).createDatabase(any(), any(), any());
        // The rollback has read its registry by now, so its transaction holds a connection for as long as it waits here.
        doAnswer(invocation -> {
            rollbacksHoldingConnection.countDown();
            releaseRollbacks.await(1, TimeUnit.MINUTES);
            return invocation.callRealMethod();
        }).when(userService).deleteDatabaseUsers(any());
    }

    @AfterEach
    void cleanup() {
        releaseAdapter.countDown();
        releaseRollbacks.countDown();
        databaseRegistryDbaasRepository.findAllDatabaseRegistersAnyLogType()
                .forEach(databaseRegistryDbaasRepository::delete);
    }

    @Test
    void testCreationRollbackRemovesRegistry_ListenerWaitsForConnectionWhilePoolExhausted() throws Exception {
        List<String> namespaces = IntStream.range(0, REQUESTS).mapToObj(i -> NAMESPACE_PREFIX + i).toList();
        ExecutorService executor = Executors.newVirtualThreadPerTaskExecutor();
        try {
            List<CompletableFuture<Response>> responses = namespaces.stream()
                    .map(namespace -> CompletableFuture.supplyAsync(() -> putDatabase(namespace), executor))
                    .toList();
            assertTrue(requestsInAdapter.await(SETUP_TIMEOUT.toSeconds(), TimeUnit.SECONDS),
                    "not every request reached the adapter call");
            await().atMost(SETUP_TIMEOUT).untilAsserted(() ->
                    assertEquals(TABLE_LISTENERS, dataSource.getMetrics().activeCount(),
                            "connections in use after the registries are saved"));

            releaseAdapter.countDown();
            assertTrue(rollbacksHoldingConnection.await(SETUP_TIMEOUT.toSeconds(), TimeUnit.SECONDS),
                    "not every free connection is held by a rollback");
            await().atMost(SETUP_TIMEOUT).untilAsserted(() ->
                    assertEquals(1, dataSource.getMetrics().awaitingCount(),
                            "rollbacks waiting for a connection"));

            sendClassifierNotification();
            await().atMost(SETUP_TIMEOUT).untilAsserted(() ->
                    assertEquals(2, dataSource.getMetrics().awaitingCount(),
                            "rollbacks and the classifier listener waiting for a connection"));

            releaseRollbacks.countDown();
            CompletableFuture.allOf(responses.toArray(CompletableFuture[]::new)).get(1, TimeUnit.MINUTES);

            Map<String, List<DbState.DatabaseStateStatus>> leftovers = leftoverRegistryStates(namespaces);
            assertAll(
                    () -> assertEquals(Collections.nCopies(REQUESTS, INTERNAL_SERVER_ERROR.getStatusCode()),
                            responses.stream().map(response -> response.join().statusCode()).toList(),
                            "statuses of the creation requests"),
                    () -> assertEquals(Map.of(), leftovers,
                            "registry records left in PostgreSQL by the rollbacks, by namespace"));
        } finally {
            releaseAdapter.countDown();
            releaseRollbacks.countDown();
            executor.close();
        }
    }

    // The pool is exhausted by now, so the notification goes through a connection of its own.
    private void sendClassifierNotification() throws Exception {
        try (Connection connection = DriverManager.getConnection(jdbcUrl, JdbcUtils.DEFAULT_USERNAME, JdbcUtils.DEFAULT_PASSWORD);
             PreparedStatement statement = connection.prepareStatement("SELECT pg_notify('classifier_table_changes_event', ?)")) {
            statement.setString(1, UUID.randomUUID().toString());
            statement.execute();
        }
    }

    private Map<String, List<DbState.DatabaseStateStatus>> leftoverRegistryStates(List<String> namespaces) {
        Map<String, List<DbState.DatabaseStateStatus>> leftovers = new LinkedHashMap<>();
        for (String namespace : namespaces) {
            List<DbState.DatabaseStateStatus> states = QuarkusTransaction.requiringNew().call(() -> {
                databaseRegistryRepository.getEntityManager().clear();
                return databaseRegistryRepository.findByNamespace(namespace).stream()
                        .map(registry -> registry.getDatabase().getDbState().getDatabaseState())
                        .toList();
            });
            if (!states.isEmpty()) {
                leftovers.put(namespace, states);
            }
        }
        return leftovers;
    }

    private Response putDatabase(String namespace) {
        DatabaseCreateRequestV3 request = new DatabaseCreateRequestV3();
        request.setClassifier(new TreeMap<>(Map.of(
                "scope", "service",
                "namespace", namespace,
                "microserviceName", MICROSERVICE
        )));
        request.setType("clickhouse");
        request.setOriginService(MICROSERVICE);
        return given()
                .auth().preemptive().basic("cluster-dba", "someDefaultPassword")
                .contentType(MediaType.APPLICATION_JSON)
                .accept(MediaType.APPLICATION_JSON)
                .body(request)
                .when()
                .put("/api/v3/dbaas/" + namespace + "/databases");
    }

    public static class SmallPoolProfile implements QuarkusTestProfile {
        @Override
        public Map<String, String> getConfigOverrides() {
            return Map.of(
                    "quarkus.datasource.jdbc.max-size", String.valueOf(MAX_POOL_SIZE),
                    "quarkus.datasource.jdbc.acquisition-timeout", ACQUISITION_TIMEOUT_SECONDS + "S");
        }
    }
}
